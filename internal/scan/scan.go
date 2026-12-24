// Package scan speaks the Samsung SMFP scanner protocol used by the SCX-3200.
//
// It is a Go port of the parts of SANE's xerox_mfp backend that this model
// needs: (C) 2008-2016 ABC <abc@telekom.ru>, (C) 2010 Alexander Kuznetsov,
// GPL v2 or later with the SANE exception. JPEG transfer is left out on
// purpose: raw transfer is the older, common path.
package scan

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
)

// Transport is one open connection to the scanner interface.
type Transport interface {
	Write(b []byte) error
	// ReadFull fills b completely.
	ReadFull(b []byte) error
	// Drain throws away stale input after an error.
	Drain()
	io.Closer
}

const (
	cmdAbort    = 0x06
	cmdInquiry  = 0x12
	cmdReserve  = 0x16
	cmdRelease  = 0x17
	cmdWindow   = 0x24
	cmdRead     = 0x28
	cmdReadImg  = 0x29
	cmdPosition = 0x31

	statusCheck  = 0x02
	statusCancel = 0x04
	statusBusy   = 0x08

	msgProduct = 0x10
	msgLast    = 0x81

	docFlatbed = 0x40
)

// Mode is the pixel type.
type Mode byte

const (
	Lineart Mode = 0x00
	Gray    Mode = 0x03
	Color   Mode = 0x05
)

// Errors the user can act on.
var (
	ErrBusy     = errors.New("scanner is busy")
	ErrCover    = errors.New("scanner cover is open")
	ErrLocked   = errors.New("scanner carriage is locked")
	ErrArea     = errors.New("scan area refused by the scanner")
	ErrCanceled = errors.New("scan cancelled at the machine")
)

// Info is the answer to INQUIRY.
type Info struct {
	Vendor, Model string
	DPIs          []int
	Modes         byte // bit mask as sent by the device
	MaxW, MaxH    int  // flatbed, 1/1200 inch
	PlanarColor   bool // colour lines come as RRR GGG BBB
}

// Known is what a real SCX-3200 answered, for when the machine is off.
var Known = Info{Vendor: "Samsung", Model: "SCX-3200 Series", DPIs: []int{75, 100, 150, 200, 300, 600, 1200},
	Modes: 43, MaxW: 10200, MaxH: 14040, PlanarColor: true}

// Scanner is a session with the device.
type Scanner struct {
	t    Transport
	res  [70]byte
	Info Info
}

func (s *Scanner) command(cmd []byte, want int) ([]byte, error) {
	if err := s.t.Write(cmd); err != nil {
		return nil, fmt.Errorf("command %#02x: %w", cmd[2], err)
	}
	if want == 0 {
		return nil, nil
	}
	r := s.res[:want]
	if err := s.t.ReadFull(r); err != nil {
		s.t.Drain()
		return nil, fmt.Errorf("command %#02x: reply: %w", cmd[2], err)
	}
	if r[0] != 0xa8 || int(r[2])+3 != want {
		s.t.Drain()
		return nil, fmt.Errorf("command %#02x: unexpected reply % x", cmd[2], r[:8])
	}
	switch cmd[2] {
	case cmdWindow, cmdPosition, cmdRead, cmdReserve:
		switch r[1] {
		case statusBusy:
			return r, ErrBusy
		case statusCancel:
			return r, ErrCanceled
		case statusCheck:
			at := 4
			if cmd[2] == cmdRead {
				at = 12
			}
			return r, stateError(int(binary.BigEndian.Uint16(r[at:])))
		}
	}
	return r, nil
}

func stateError(st int) error {
	switch {
	case st&0x040 != 0:
		return ErrCover
	case st&0x200 != 0:
		return ErrArea
	case st&0x080 != 0: // warming up
		return ErrBusy
	case st&0x100 != 0:
		return ErrLocked
	case st&^0x001 != 0:
		return ErrBusy
	}
	return nil
}

func (s *Scanner) simple(c byte) ([]byte, error) {
	n := 32
	if c == cmdInquiry {
		n = 70
	}
	return s.command([]byte{0x1b, 0xa8, c, 0}, n)
}

// wait repeats a command until the device is no longer busy.
func (s *Scanner) wait(ctx context.Context, c byte) ([]byte, error) {
	delay := 10 * time.Millisecond
	deadline := time.Now().Add(90 * time.Second)
	for {
		r, err := s.simple(c)
		if err != ErrBusy || time.Now().After(deadline) {
			return r, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, time.Second)
	}
}

// Open identifies the scanner.
func Open(t Transport) (*Scanner, error) {
	s := &Scanner{t: t}
	r, err := s.simple(cmdInquiry)
	if err != nil {
		return nil, err
	}
	if r[3] != msgProduct {
		return nil, fmt.Errorf("unexpected inquiry reply %#02x", r[3])
	}
	id := strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < 0x20 || c > 0x7e {
			return ' '
		}
		return c
	}, string(r[4:0x24])))
	s.Info.Vendor, s.Info.Model, _ = strings.Cut(id, " ")
	// The real machine repeats the maker in the model field.
	s.Info.Model = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s.Info.Model), s.Info.Vendor+" "))
	bits := int(r[0x37])<<16 | int(r[0x24])<<8 | int(r[0x25])
	// Bit order from xerox_mfp's inq_dpi_bits; only sizes a flatbed page needs.
	for _, d := range []struct{ bit, dpi int }{{0, 75}, {12, 100}, {1, 150}, {4, 200}, {5, 300}, {8, 600}, {11, 1200}} {
		if bits&(1<<d.bit) != 0 {
			s.Info.DPIs = append(s.Info.DPIs, d.dpi)
		}
	}
	s.Info.Modes = r[0x27]
	s.Info.MaxW = int(binary.BigEndian.Uint32(r[0x28:]))
	s.Info.MaxH = int(binary.BigEndian.Uint32(r[0x3c:]))
	if s.Info.MaxH == 0 {
		s.Info.MaxH = int(binary.BigEndian.Uint32(r[0x2c:]))
	}
	s.Info.PlanarColor = r[0x31] != 0
	return s, nil
}

var dpiCode = map[int]byte{75: 0, 150: 2, 300: 5, 600: 7, 1200: 8, 200: 9, 100: 10}

// Params describes one scan. Sizes are in 1/1200 inch; W or H 0 means all.
type Params struct {
	DPI        int
	Mode       Mode
	X, Y, W, H int
	Threshold  int // 30..70 percent, line art only
}

// Image is a finished scan.
type Image struct {
	Mode   Mode
	DPI    int
	W, H   int
	Stride int
	Pix    []byte // Color: RGB, Gray: 0 = black, Lineart: MSB first, 1 = black
}

// Scan runs one flatbed scan. progress gets 0..1 and may be nil.
func (s *Scanner) Scan(ctx context.Context, p Params, progress func(float64)) (img *Image, err error) {
	code, ok := dpiCode[p.DPI]
	if !ok {
		return nil, fmt.Errorf("resolution %d is not supported", p.DPI)
	}
	if p.Mode != Color && p.Mode != Gray && p.Mode != Lineart {
		return nil, fmt.Errorf("mode %#x is not supported", byte(p.Mode))
	}
	if s.Info.MaxW <= 0 || s.Info.MaxH <= 0 {
		return nil, errors.New("scanner did not report its glass size")
	}
	p.X, p.Y = min(max(p.X, 0), s.Info.MaxW-120), min(max(p.Y, 0), s.Info.MaxH-120)
	if p.W <= 0 {
		p.W = s.Info.MaxW
	}
	if p.H <= 0 {
		p.H = s.Info.MaxH
	}
	p.W, p.H = min(p.W, s.Info.MaxW-p.X), min(p.H, s.Info.MaxH-p.Y)

	if _, err = s.wait(ctx, cmdReserve); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			s.simple(cmdAbort)
		}
		s.simple(cmdRelease)
	}()

	w := make([]byte, 25)
	copy(w, []byte{0x1b, 0xa8, cmdWindow, 0x13, 0x30})
	binary.BigEndian.PutUint32(w[5:], uint32(p.W))
	binary.BigEndian.PutUint32(w[9:], uint32(p.H))
	w[13], w[14] = code, code
	w[15], w[16] = byte(p.X/1200), byte(p.X%1200*100/1200)
	w[17], w[18] = byte(p.Y/1200), byte(p.Y%1200*100/1200)
	w[19] = byte(p.Mode)
	if p.Threshold == 0 {
		p.Threshold = 50
	}
	w[22] = byte((min(max(p.Threshold, 30), 70) - 30) / 10)
	w[23] = docFlatbed
	if _, err = s.command(w, 32); err != nil && err != ErrBusy {
		return nil, err
	}
	if _, err = s.wait(ctx, cmdPosition); err != nil {
		return nil, err
	}

	// The real base resolutions were measured by the SANE authors.
	img = &Image{Mode: p.Mode, DPI: p.DPI}
	img.W = int(float64(p.W) * float64(p.DPI) / 1180)
	img.H = int(float64(p.H) * float64(p.DPI) / 1213.9)

	y := 0
	for {
		r, err := s.wait(ctx, cmdRead)
		if err != nil {
			return nil, err
		}
		size := int(binary.BigEndian.Uint32(r[4:]))
		lines := int(binary.BigEndian.Uint16(r[8:]))
		across := int(binary.BigEndian.Uint16(r[10:]))
		last := r[3] == msgLast
		row := across
		if p.Mode == Color {
			row *= 3
		}
		if size < lines*row || size > 64<<20 || across == 0 {
			return nil, fmt.Errorf("bad block: %d bytes for %d lines of %d", size, lines, row)
		}
		if img.Pix == nil {
			have := across
			if p.Mode == Lineart {
				have *= 8
				img.W &^= 7
			}
			img.W = min(img.W, have)
			switch p.Mode {
			case Color:
				img.Stride = img.W * 3
			case Gray:
				img.Stride = img.W
			default:
				img.W = max(img.W, 8)
				img.Stride = img.W / 8
			}
			img.Pix = make([]byte, img.Stride*img.H)
			if p.Mode != Lineart {
				for i := range img.Pix {
					img.Pix[i] = 0xff
				}
			}
		}
		if _, err := s.command([]byte{0x1b, 0xa8, cmdReadImg, 0}, 0); err != nil {
			return nil, err
		}
		block := make([]byte, size)
		for off := 0; off < size; {
			n := min(size-off, 1<<16)
			if err := s.t.ReadFull(block[off : off+n]); err != nil {
				return nil, fmt.Errorf("image data: %w", err)
			}
			off += n
		}
		for l := 0; l < lines && y < img.H; l, y = l+1, y+1 {
			src, dst := block[l*row:(l+1)*row], img.Pix[y*img.Stride:(y+1)*img.Stride]
			if p.Mode == Color && s.Info.PlanarColor {
				for x := 0; x < img.W; x++ {
					dst[x*3], dst[x*3+1], dst[x*3+2] = src[x], src[across+x], src[2*across+x]
				}
			} else {
				copy(dst, src)
			}
		}
		if progress != nil {
			progress(math.Min(1, float64(y)/float64(img.H)))
		}
		if last {
			return img, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
}

// Close ends the session.
func (s *Scanner) Close() error { return s.t.Close() }
