package usb

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"scx3200/internal/lang"
	"scx3200/internal/scan"
)

var (
	guidUSBPrint = windows.GUID{Data1: 0x28d78fad, Data2: 0x5a12, Data3: 0x11d1, Data4: [8]byte{0xae, 0x5b, 0x00, 0x00, 0xf8, 0x03, 0xa8, 0xc2}}
	// Interface that winusb.sys registers for every device it runs.
	guidWinUSB = windows.GUID{Data1: 0xdee824ef, Data2: 0x729b, Data3: 0x4a0e, Data4: [8]byte{0x9c, 0x14, 0xb7, 0x11, 0x7d, 0x33, 0xa8, 0x17}}
	// Written by "scx3200 ajustar-scanner" when the one above is missing.
	guidOwn = windows.GUID{Data1: 0x7d1c3f52, Data2: 0x3b0e, Data3: 0x4c58, Data4: [8]byte{0x9a, 0x41, 0x5c, 0xf8, 0x32, 0x00, 0x04, 0xe8}}
)

func interfaces(g windows.GUID) []string {
	const present = 0
	all, err := windows.CM_Get_Device_Interface_List("", &g, present)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range all {
		if isOurs(p) {
			out = append(out, p)
		}
	}
	return out
}

func openPath(p string) (windows.Handle, error) {
	s, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(s, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
}

// overlapped runs one asynchronous call and waits for it. giveUp is asked five
// times a second, with the time waited so far, and ends the wait by returning an error.
func overlapped(h windows.Handle, giveUp func(waited time.Duration) error, start func(o *windows.Overlapped) error) (uint32, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)
	o := &windows.Overlapped{HEvent: ev}
	if err := start(o); err != nil && err != windows.ERROR_IO_PENDING {
		return 0, err
	}
	var n uint32
	var stop error
	began := time.Now()
	for {
		r, err := windows.WaitForSingleObject(ev, 200)
		if err != nil {
			stop = err
			break
		}
		if r == windows.WAIT_OBJECT_0 {
			break
		}
		if stop = giveUp(time.Since(began)); stop != nil {
			break
		}
	}
	if stop != nil {
		windows.CancelIoEx(h, o)
	}
	// Always wait for the driver to let go of the buffer.
	err = windows.GetOverlappedResult(h, o, &n, true)
	if stop != nil && err != nil {
		return n, stop
	}
	return n, err
}

// Printer is the USB printer port.
type Printer struct{}

func openPrinter() (windows.Handle, error) {
	list := interfaces(guidUSBPrint)
	if len(list) == 0 {
		return 0, ErrNoPrinter
	}
	var last error
	for _, p := range list {
		h, err := openPath(p)
		if err == nil {
			return h, nil
		}
		last = fmt.Errorf("%s: %w", p, err)
	}
	return 0, last
}

type printerConn struct {
	h   windows.Handle
	ctx context.Context
}

// Open implements ipp.Port.
func (Printer) Open(ctx context.Context) (io.WriteCloser, error) {
	h, err := openPrinter()
	if err != nil {
		return nil, err
	}
	// A machine that hangs takes the first bytes of a job and then nothing, so
	// ask it something small first.
	b := make([]byte, 1024)
	if _, err := ioctl(h, ioctlGet1284ID, b); err != nil {
		ioctl(h, ioctlSoftReset, nil)
		time.Sleep(2 * time.Second)
		if _, err := ioctl(h, ioctlGet1284ID, b); err != nil {
			windows.CloseHandle(h)
			return nil, fmt.Errorf("%w: %w", ErrHung, err)
		}
	}
	working.Add(1)
	return &printerConn{h: h, ctx: ctx}, nil
}

func (c *printerConn) Write(b []byte) (int, error) {
	done := 0
	for done < len(b) {
		chunk := b[done:min(len(b), done+16384)]
		// No timeout: the printer stops reading while it has no paper. A cancelled
		// job still finishes the page it is on, because the printer would take the
		// next job for the rest of this one; it is only cut when the printer is stuck.
		n, err := overlapped(c.h, func(waited time.Duration) error {
			if waited > 15*time.Second {
				return c.ctx.Err()
			}
			return nil
		}, func(o *windows.Overlapped) error {
			return windows.WriteFile(c.h, chunk, nil, o)
		})
		done += int(n)
		if err != nil {
			return done, err
		}
		if n == 0 {
			return done, io.ErrShortWrite
		}
	}
	return done, nil
}

func (c *printerConn) Close() error {
	working.Add(-1)
	return windows.CloseHandle(c.h)
}

// usbprint.h
const (
	ioctlGetLPTStatus = 0x22<<16 | 12<<2
	ioctlGet1284ID    = 0x22<<16 | 13<<2
	ioctlSoftReset    = 0x22<<16 | 16<<2
)

func ioctl(h windows.Handle, code uint32, buf []byte) (uint32, error) {
	return overlapped(h, func(waited time.Duration) error {
		if waited > 3*time.Second {
			return os.ErrDeadlineExceeded
		}
		return nil
	}, func(o *windows.Overlapped) error {
		var p *byte
		if len(buf) > 0 {
			p = &buf[0]
		}
		return windows.DeviceIoControl(h, code, nil, 0, p, uint32(len(buf)), nil, o)
	})
}

// SoftReset sends the printer class reset, the only one that needs no
// administrator. It may bring back a machine that stopped answering.
func (Printer) SoftReset() error {
	h, err := openPrinter()
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	_, err = ioctl(h, ioctlSoftReset, nil)
	return err
}

// working counts open print and scan sessions in this process.
var working atomic.Int32

var status struct {
	sync.Mutex
	at  time.Time
	val []string
}

// Reasons implements ipp.Port. The answer is kept for ten seconds.
func (Printer) Reasons() []string {
	status.Lock()
	defer status.Unlock()
	// Leave the machine alone while it prints or scans: Windows asks often, and
	// both parts share one small processor.
	if working.Load() == 0 && time.Since(status.at) > 10*time.Second {
		status.val, status.at = readStatus(), time.Now()
	}
	return status.val
}

func readStatus() []string {
	h, err := openPrinter()
	if errors.Is(err, ErrNoPrinter) {
		return []string{"offline-report"}
	}
	if err != nil {
		return nil // in use
	}
	defer windows.CloseHandle(h)
	b := make([]byte, 4)
	if _, err := ioctl(h, ioctlGetLPTStatus, b); err != nil {
		return nil
	}
	const notError, paperEmpty = 0x08, 0x20
	switch v := binary.LittleEndian.Uint32(b); {
	case v&paperEmpty != 0:
		return []string{"media-empty-error"}
	case v&notError == 0:
		return []string{"other-warning"}
	}
	return nil
}

// DeviceID returns the IEEE 1284 identification string.
func (Printer) DeviceID() (string, error) {
	h, err := openPrinter()
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	b := make([]byte, 1024)
	n, err := ioctl(h, ioctlGet1284ID, b)
	if err != nil {
		return "", err
	}
	if n <= 2 {
		return "", lang.Error("empty answer", "resposta vazia")
	}
	return strings.TrimRight(string(b[2:n]), "\x00"), nil // two length bytes first
}

var (
	winusb          = windows.NewLazySystemDLL("winusb.dll")
	pInitialize     = winusb.NewProc("WinUsb_Initialize")
	pFree           = winusb.NewProc("WinUsb_Free")
	pQueryInterface = winusb.NewProc("WinUsb_QueryInterfaceSettings")
	pQueryPipe      = winusb.NewProc("WinUsb_QueryPipe")
	pSetPipePolicy  = winusb.NewProc("WinUsb_SetPipePolicy")
	pReadPipe       = winusb.NewProc("WinUsb_ReadPipe")
	pWritePipe      = winusb.NewProc("WinUsb_WritePipe")
	pFlushPipe      = winusb.NewProc("WinUsb_FlushPipe")
	pResetPipe      = winusb.NewProc("WinUsb_ResetPipe")
)

// PIPE_TRANSFER_TIMEOUT in winusbio.h
const pipeTransferTimeout = 3

type scannerConn struct {
	h       windows.Handle
	usb     uintptr
	in, out uint8
	packet  int
	rest    []byte
}

// OpenScanner opens the scanner interface.
func OpenScanner() (scan.Transport, error) {
	list := append(interfaces(guidWinUSB), interfaces(guidOwn)...)
	if len(list) == 0 {
		return nil, ErrNoScanner
	}
	var last error
	for _, p := range list {
		c, err := openWinUSB(p)
		if err == nil {
			return c, nil
		}
		last = fmt.Errorf("%s: %w", p, err)
	}
	return nil, last
}

func openWinUSB(path string) (*scannerConn, error) {
	h, err := openPath(path)
	if err != nil {
		return nil, err
	}
	c := &scannerConn{h: h}
	working.Add(1) // Close takes it back
	if r, _, e := pInitialize.Call(uintptr(h), uintptr(unsafe.Pointer(&c.usb))); r == 0 {
		c.Close()
		return nil, e
	}
	var desc [9]byte // USB_INTERFACE_DESCRIPTOR
	if r, _, e := pQueryInterface.Call(c.usb, 0, uintptr(unsafe.Pointer(&desc[0]))); r == 0 {
		c.Close()
		return nil, e
	}
	for i := 0; i < int(desc[4]); i++ {
		var pipe struct { // WINUSB_PIPE_INFORMATION
			Type     int32
			ID       uint8
			Packet   uint16
			Interval uint8
		}
		if r, _, _ := pQueryPipe.Call(c.usb, 0, uintptr(i), uintptr(unsafe.Pointer(&pipe))); r == 0 || pipe.Type != 2 {
			continue
		}
		if pipe.ID&0x80 != 0 && c.in == 0 {
			c.in, c.packet = pipe.ID, int(pipe.Packet)
		} else if pipe.ID&0x80 == 0 && c.out == 0 {
			c.out = pipe.ID
		}
	}
	if c.in == 0 || c.out == 0 || c.packet == 0 {
		c.Close()
		return nil, lang.Error("the interface lacks the two bulk pipes expected", "a interface não tem os dois canais bulk esperados")
	}
	c.timeout(c.in, 30000)
	c.timeout(c.out, 30000)
	return c, nil
}

func (c *scannerConn) timeout(pipe uint8, ms uint32) {
	pSetPipePolicy.Call(c.usb, uintptr(pipe), pipeTransferTimeout, 4, uintptr(unsafe.Pointer(&ms)))
}

func (c *scannerConn) Write(b []byte) error {
	var n uint32
	if r, _, e := pWritePipe.Call(c.usb, uintptr(c.out), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&n)), 0); r == 0 {
		// No WinUsb_ResetPipe here: clearing a halt on the OUT pipe hangs a
		// sister model, the SCX-4521F (SANE issue 706).
		return e
	}
	if int(n) != len(b) {
		return io.ErrShortWrite
	}
	return nil
}

// ReadFull asks for whole packets only, so a short packet can never overflow
// the request, and keeps what was not wanted yet.
func (c *scannerConn) ReadFull(b []byte) error {
	for len(b) > 0 {
		if len(c.rest) == 0 {
			buf := make([]byte, (len(b)+c.packet-1)/c.packet*c.packet)
			var n uint32
			if r, _, e := pReadPipe.Call(c.usb, uintptr(c.in), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), 0); r == 0 {
				if e != windows.ERROR_SEM_TIMEOUT { // a slow answer is not a stall
					pResetPipe.Call(c.usb, uintptr(c.in))
				}
				return e
			}
			if n == 0 {
				continue // zero length packet between messages
			}
			c.rest = buf[:n]
		}
		n := copy(b, c.rest)
		b, c.rest = b[n:], c.rest[n:]
	}
	return nil
}

func (c *scannerConn) Drain() {
	c.rest = nil
	c.timeout(c.in, 100)
	buf := make([]byte, 64*c.packet)
	for i := 0; i < 256; i++ {
		var n uint32
		if r, _, _ := pReadPipe.Call(c.usb, uintptr(c.in), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), 0); r == 0 || n == 0 {
			break
		}
	}
	pFlushPipe.Call(c.usb, uintptr(c.in))
	c.timeout(c.in, 30000)
}

func (c *scannerConn) Close() error {
	working.Add(-1)
	if c.usb != 0 {
		pFree.Call(c.usb)
		c.usb = 0
	}
	return windows.CloseHandle(c.h)
}

// Functions lists the parts of the device that Windows sees.
func Functions() ([]Function, error) {
	set, err := windows.SetupDiGetClassDevsEx(nil, "USB", 0, windows.DIGCF_ALLCLASSES|windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return nil, err
	}
	defer set.Close()
	var out []Function
	for i := 0; ; i++ {
		d, err := set.EnumDeviceInfo(i)
		if err == windows.ERROR_NO_MORE_ITEMS {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		id, err := set.DeviceInstanceID(d)
		if err != nil || !isOurs(id) {
			continue
		}
		get := func(p windows.SPDRP) string {
			v, _ := set.DeviceRegistryProperty(d, p)
			s, _ := v.(string)
			return s
		}
		f := Function{Instance: id, Name: get(windows.SPDRP_FRIENDLYNAME), Service: get(windows.SPDRP_SERVICE), Class: get(windows.SPDRP_CLASS)}
		if f.Name == "" {
			f.Name = get(windows.SPDRP_DEVICEDESC)
		}
		if v, err := set.DeviceRegistryProperty(d, windows.SPDRP_COMPATIBLEIDS); err == nil {
			f.Compatible, _ = v.([]string)
		}
		var st uint32
		if windows.CM_Get_DevNode_Status(&st, &f.Problem, d.DevInst, 0) != nil || st&windows.DN_HAS_PROBLEM == 0 {
			f.Problem = 0
		}
		out = append(out, f)
	}
}
