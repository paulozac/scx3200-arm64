// Package mdns tells programs on this computer that the scanner exists, the
// way network scanners do (DNS-SD, RFC 6762 and 6763). Windows then offers it
// under "Add device" and uses its own eSCL driver.
package mdns

import (
	"context"
	"errors"
	"log"
	"net"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Service is one announced service.
type Service struct {
	Instance string // may hold spaces and dots
	Type     string // "_uscan._tcp"
	Host     string // without ".local"
	Port     uint16
	Text     [][2]string
}

// Name is the full service name, with special characters escaped.
func (s Service) Name() string {
	return strings.NewReplacer(`\`, `\\`, `.`, `\.`).Replace(s.Instance) + "." + s.Type + ".local"
}

var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

const (
	ttlHost  = 120
	ttlOther = 4500
	flush    = 1 << 15 // cache-flush bit of the class
)

// addresses gives the IPv4 addresses of the interfaces in use.
func addresses() (map[int][4]byte, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	m := map[int][4]byte{}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				m[i.Index] = [4]byte(n.IP.To4())
				break
			}
		}
	}
	return m, nil
}

func (s Service) names() (inst, typ, host, all dnsmessage.Name, err error) {
	// dnsmessage splits names at dots, so an instance name cannot hold one here
	n := strings.ReplaceAll(s.Instance, ".", " ") + "." + s.Type + ".local."
	inst, e1 := dnsmessage.NewName(n)
	typ, e2 := dnsmessage.NewName(s.Type + ".local.")
	host, e3 := dnsmessage.NewName(s.Host + ".local.")
	all = dnsmessage.MustNewName("_services._dns-sd._udp.local.")
	return inst, typ, host, all, errors.Join(e1, e2, e3)
}

// response builds an answer with every record of the service; ttl 0 withdraws it.
func (s Service) response(ip [4]byte, bye bool) ([]byte, error) {
	inst, typ, host, all, err := s.names()
	if err != nil {
		return nil, err
	}
	h := func(n dnsmessage.Name, ttl uint32, unique bool) dnsmessage.ResourceHeader {
		c := dnsmessage.ClassINET
		if unique {
			c |= flush
		}
		if bye {
			ttl = 0
		}
		return dnsmessage.ResourceHeader{Name: n, Class: c, TTL: ttl}
	}
	var txt []string
	for _, kv := range s.Text {
		txt = append(txt, kv[0]+"="+kv[1])
	}
	m := dnsmessage.Message{
		Header: dnsmessage.Header{Response: true, Authoritative: true},
		Answers: []dnsmessage.Resource{
			{Header: h(typ, ttlOther, false), Body: &dnsmessage.PTRResource{PTR: inst}},
			{Header: h(all, ttlOther, false), Body: &dnsmessage.PTRResource{PTR: typ}},
			{Header: h(inst, ttlHost, true), Body: &dnsmessage.SRVResource{Port: s.Port, Target: host}},
			{Header: h(inst, ttlOther, true), Body: &dnsmessage.TXTResource{TXT: txt}},
			{Header: h(host, ttlHost, true), Body: &dnsmessage.AResource{A: ip}},
		},
	}
	return m.Pack()
}

// asks reports whether a packet is a query about this service.
func (s Service) asks(b []byte) bool {
	inst, typ, host, all, err := s.names()
	var p dnsmessage.Parser
	h, e := p.Start(b)
	if err != nil || e != nil || h.Response {
		return false
	}
	qs, err := p.AllQuestions()
	if err != nil {
		return false
	}
	for _, q := range qs {
		for _, n := range []dnsmessage.Name{inst, typ, host, all} {
			if strings.EqualFold(q.Name.String(), n.String()) {
				return true
			}
		}
	}
	return false
}

// Respond announces the service itself, without help from the system, until ctx ends.
func Respond(ctx context.Context, s Service, l *log.Logger) error {
	if _, err := s.response([4]byte{}, false); err != nil {
		return err
	}
	joined := map[int]*net.UDPConn{}
	ips := map[int][4]byte{}
	ask := make(chan int, 16)
	say := func(bye bool) {
		for i, c := range joined {
			if b, err := s.response(ips[i], bye); err == nil {
				c.WriteToUDP(b, group)
			}
		}
	}
	defer func() {
		say(true)
		for _, c := range joined {
			c.Close()
		}
	}()
	refresh := func() {
		now, err := addresses()
		if err != nil {
			return
		}
		for i, c := range joined {
			if now[i] != ips[i] {
				c.Close()
				delete(joined, i)
			}
		}
		for i, ip := range now {
			if joined[i] != nil {
				continue
			}
			c, err := listen(ctx, ip)
			if err != nil {
				l.Printf("announcement: %v: %v", net.IP(ip[:]), err)
				continue
			}
			joined[i], ips[i] = c, ip
			go func() {
				b := make([]byte, 9000)
				for {
					n, _, err := c.ReadFromUDP(b)
					if err != nil {
						return
					}
					if s.asks(b[:n]) {
						select {
						case ask <- i:
						default:
						}
					}
				}
			}()
		}
	}
	refresh()
	if len(joined) == 0 {
		return errors.New("no network to announce the scanner on")
	}
	say(false)
	first := time.NewTimer(time.Second) // RFC 6762 asks for a second announcement
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-first.C:
			say(false)
		case <-ask:
			time.Sleep(20 * time.Millisecond)
			for len(ask) > 0 { // one answer is enough for a burst of questions
				<-ask
			}
			say(false)
		case <-tick.C:
			refresh()
			say(false)
		}
	}
}

func listen(ctx context.Context, ip [4]byte) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: reuse}
	pc, err := lc.ListenPacket(ctx, "udp4", ":5353")
	if err != nil {
		return nil, err
	}
	c := pc.(*net.UDPConn)
	if err := join(c, ip); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
