// Package fakescan imitates the scanner side of the protocol so the real code
// (and SANE's own backend, over TCP) can be tested without the machine.
// It is a guess built from the SANE source, not from a capture of an SCX-3200.
package fakescan

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
)

const (
	MaxW = 10200 // 8.5 in
	MaxH = 14040 // 11.7 in
	pad  = 16
)

// Device keeps the state of one imaginary scanner.
type Device struct {
	Planar bool
	Busy   int // how many commands answer "busy" first

	mu      sync.Mutex
	Windows int
	Aborts  int
	Release int
}

// Pixel is the test picture: a gradient with a black frame marker top left.
func Pixel(x, y, c int) byte {
	if x < 40 && y < 40 {
		return 0
	}
	return byte(64 + (x/8+y/4*(c+1))%160)
}

// Serve answers commands on rw until it is closed.
func (d *Device) Serve(rw io.ReadWriter) error {
	var dpi, mode, w, h, lines, y int
	var block []byte
	reply := func(n int, status, msg byte, f func(r []byte)) error {
		r := make([]byte, n)
		r[0], r[1], r[2], r[3] = 0xa8, status, byte(n-3), msg
		if f != nil {
			f(r)
		}
		_, err := rw.Write(r)
		return err
	}
	for {
		c := make([]byte, 4)
		if _, err := io.ReadFull(rw, c); err != nil {
			return err
		}
		d.mu.Lock()
		busy := d.Busy > 0 && (c[2] == 0x16 || c[2] == 0x31 || c[2] == 0x28)
		if busy {
			d.Busy--
		}
		d.mu.Unlock()
		if busy {
			if err := reply(32, 8, 0x20, nil); err != nil {
				return err
			}
			continue
		}
		var err error
		switch c[2] {
		case 0x12:
			err = reply(70, 0, 0x10, func(r []byte) {
				for i := 4; i < 0x24; i++ {
					r[i] = ' '
				}
				copy(r[4:], "Samsung")
				copy(r[12:], "Samsung SCX-3200 Series")
				bits := 1<<0 | 1<<1 | 1<<4 | 1<<5 | 1<<8 | 1<<11 | 1<<12
				r[0x24], r[0x25] = byte(bits>>8), byte(bits)
				r[0x27] = 0x2b
				binary.BigEndian.PutUint32(r[0x28:], MaxW)
				binary.BigEndian.PutUint32(r[0x2c:], MaxH)
				binary.BigEndian.PutUint32(r[0x3c:], MaxH)
				if d.Planar {
					r[0x31] = 1
				}
			})
		case 0x24:
			b := make([]byte, 21)
			if _, err := io.ReadFull(rw, b); err != nil {
				return err
			}
			b = append(c, b...)
			dpi = map[byte]int{0: 75, 2: 150, 5: 300, 7: 600, 9: 200, 10: 100}[b[13]]
			mode = int(b[19])
			// a real device rounds the line up a little
			w = (int(binary.BigEndian.Uint32(b[5:]))*dpi/1180 + 15) &^ 15
			h = int(binary.BigEndian.Uint32(b[9:])) * dpi / 1200
			y = 0
			d.mu.Lock()
			d.Windows++
			d.mu.Unlock()
			err = reply(32, 0, 0x30, nil)
		case 0x28:
			lines = min(100, h-y)
			block = nil
			for l := 0; l < lines; l++ {
				switch {
				case mode == 5 && d.Planar:
					for ch := 0; ch < 3; ch++ {
						for x := 0; x < w; x++ {
							block = append(block, Pixel(x, y+l, ch))
						}
					}
				case mode == 5:
					for x := 0; x < w; x++ {
						block = append(block, Pixel(x, y+l, 0), Pixel(x, y+l, 1), Pixel(x, y+l, 2))
					}
				case mode == 3:
					for x := 0; x < w; x++ {
						block = append(block, Pixel(x, y+l, 0))
					}
				default:
					for x := 0; x < w; x += 8 {
						var v byte
						for k := 0; k < 8; k++ {
							if Pixel(x+k, y+l, 0) < 128 {
								v |= 0x80 >> k
							}
						}
						block = append(block, v)
					}
				}
			}
			block = append(block, make([]byte, pad)...)
			msg := byte(0x80)
			if y+lines >= h {
				msg = 0x81
			}
			err = reply(32, 0, msg, func(r []byte) {
				binary.BigEndian.PutUint32(r[4:], uint32(len(block)))
				binary.BigEndian.PutUint16(r[8:], uint16(lines))
				a := w
				if mode < 3 {
					a = w / 8
				}
				binary.BigEndian.PutUint16(r[10:], uint16(a))
			})
		case 0x29:
			// READ may be asked twice for one block (SANE 1.2 does); only this moves on
			_, err = rw.Write(block)
			y += lines
		default:
			d.mu.Lock()
			if c[2] == 6 {
				d.Aborts++
			}
			if c[2] == 0x17 {
				d.Release++
			}
			d.mu.Unlock()
			err = reply(32, 0, 0x20, nil)
		}
		if err != nil {
			return err
		}
	}
}

// Listen serves the device over TCP, one client at a time.
func (d *Device) Listen(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		d.Serve(c)
		c.Close()
	}
}

// Conn adapts a stream to the scan.Transport interface.
type Conn struct{ net.Conn }

func (c Conn) Write(b []byte) error    { _, err := c.Conn.Write(b); return err }
func (c Conn) ReadFull(b []byte) error { _, err := io.ReadFull(c.Conn, b); return err }
func (c Conn) Drain()                  {}
