package mdns

import (
	"context"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func reuse(_, _ string, c syscall.RawConn) error {
	var err error
	return errors.Join(c.Control(func(fd uintptr) {
		err = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, windows.SO_REUSEADDR, 1)
	}), err)
}

// join leaves IP_MULTICAST_LOOP on, its default: the questions that matter
// come from this same computer.
func join(u *net.UDPConn, ip [4]byte) error {
	c, err := u.SyscallConn()
	if err != nil {
		return err
	}
	var e error
	return errors.Join(c.Control(func(fd uintptr) {
		h := syscall.Handle(fd)
		e = errors.Join(
			syscall.SetsockoptIPMreq(h, syscall.IPPROTO_IP, syscall.IP_ADD_MEMBERSHIP, &syscall.IPMreq{Multiaddr: [4]byte{224, 0, 0, 251}, Interface: ip}),
			syscall.SetsockoptInet4Addr(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, ip),
			syscall.SetsockoptInt(h, syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 255))
	}), e)
}

var (
	dnsapi     = windows.NewLazySystemDLL("dnsapi.dll")
	construct  = dnsapi.NewProc("DnsServiceConstructInstance")
	freeInst   = dnsapi.NewProc("DnsServiceFreeInstance")
	register   = dnsapi.NewProc("DnsServiceRegister")
	deregister = dnsapi.NewProc("DnsServiceDeRegister")
	browse     = dnsapi.NewProc("DnsServiceBrowse")
	browseStop = dnsapi.NewProc("DnsServiceBrowseCancel")
)

const pending = 9506 // DNS_REQUEST_PENDING

type registerRequest struct { // DNS_SERVICE_REGISTER_REQUEST
	version, iface uint32
	instance       uintptr
	callback, ctx  uintptr
	credentials    uintptr
	unicast        int32
}

type browseRequest struct { // DNS_SERVICE_BROWSE_REQUEST
	version, iface uint32
	name           *uint16
	callback, ctx  uintptr
}

type cancel struct{ reserved uintptr }

// Callbacks are never freed by Go, so there is one of each, and the calls
// below run one at a time.
var (
	mu         sync.Mutex
	registered = make(chan uint32, 4)
	seen       = make(chan string, 64)

	onRegister = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(status, _, inst uintptr) uintptr {
			if inst != 0 {
				freeInst.Call(inst)
			}
			select {
			case registered <- uint32(status):
			default:
			}
			return 0
		})
	})
	onBrowse = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(status, _ uintptr, rec *windows.DNSRecord) uintptr {
			for r := rec; r != nil && uint32(status) == 0; r = r.Next {
				if r.Type == windows.DNS_TYPE_PTR {
					p := *(**uint16)(unsafe.Pointer(&r.Data[0]))
					select {
					case seen <- windows.UTF16PtrToString(p):
					default:
					}
				}
			}
			if rec != nil {
				windows.DnsRecordListFree(rec, 1) // DnsFreeRecordList
			}
			return 0
		})
	})
)

// Register has Windows itself announce the service while this process lives.
// The returned function withdraws it.
func Register(s Service) (func(), error) {
	mu.Lock()
	defer mu.Unlock()
	if err := errors.Join(construct.Find(), register.Find(), deregister.Find()); err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(s.Name())
	if err != nil {
		return nil, err
	}
	host, err := windows.UTF16PtrFromString(s.Host + ".local")
	if err != nil {
		return nil, err
	}
	var keys, values []*uint16
	for _, kv := range s.Text {
		k, e1 := windows.UTF16PtrFromString(kv[0])
		v, e2 := windows.UTF16PtrFromString(kv[1])
		if err := errors.Join(e1, e2); err != nil {
			return nil, err
		}
		keys, values = append(keys, k), append(values, v)
	}
	inst, _, err := construct.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(host)), 0, 0, uintptr(s.Port), 0, 0,
		uintptr(len(keys)), uintptr(unsafe.Pointer(&keys[0])), uintptr(unsafe.Pointer(&values[0])))
	if inst == 0 {
		return nil, fmt.Errorf("DnsServiceConstructInstance: %w", err)
	}
	req := &registerRequest{version: 1, instance: inst, callback: onRegister()}
	for len(registered) > 0 {
		<-registered
	}
	r, _, _ := register.Call(uintptr(unsafe.Pointer(req)), 0)
	if r != pending {
		freeInst.Call(inst)
		return nil, fmt.Errorf("DnsServiceRegister: %w", syscall.Errno(r))
	}
	select {
	case st := <-registered:
		if st != 0 {
			freeInst.Call(inst)
			return nil, fmt.Errorf("DnsServiceRegister: %w", syscall.Errno(st))
		}
	case <-time.After(10 * time.Second):
		// inst stays allocated: Windows may still be using it
		return nil, errors.New("DnsServiceRegister: no answer")
	}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if r, _, _ := deregister.Call(uintptr(unsafe.Pointer(req)), 0); r == pending {
			select {
			case <-registered:
			case <-time.After(3 * time.Second):
				return
			}
		}
		freeInst.Call(inst)
	}, nil
}

// Visible asks Windows which services of this type it sees and reports
// whether one belongs to s.
func Visible(ctx context.Context, s Service, wait time.Duration) (bool, error) {
	mu.Lock()
	defer mu.Unlock()
	if err := errors.Join(browse.Find(), browseStop.Find()); err != nil {
		return false, err
	}
	name, err := windows.UTF16PtrFromString(s.Type + ".local")
	if err != nil {
		return false, err
	}
	for len(seen) > 0 {
		<-seen
	}
	req, c := &browseRequest{version: 1, name: name, callback: onBrowse()}, &cancel{}
	r, _, _ := browse.Call(uintptr(unsafe.Pointer(req)), uintptr(unsafe.Pointer(c)))
	if r != pending {
		return false, fmt.Errorf("DnsServiceBrowse: %w", syscall.Errno(r))
	}
	defer func() {
		browseStop.Call(uintptr(unsafe.Pointer(c)))
		runtime.KeepAlive(req)
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	plain := strings.NewReplacer(`\`, "")
	for {
		select {
		case n := <-seen:
			if strings.HasPrefix(strings.ToLower(plain.Replace(n)), strings.ToLower(plain.Replace(s.Instance))+".") {
				return true, nil
			}
		case <-t.C:
			return false, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}
