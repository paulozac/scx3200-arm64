package raster

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"scx3200/internal/qpdl"
)

// PWG 5102.4 page header fields used here (byte offsets).
const (
	hdrSize   = 1796
	offXRes   = 276
	offYRes   = 280
	offPageW  = 352
	offPageH  = 356
	offWidth  = 372
	offHeight = 376
	offBPC    = 384
	offBPP    = 388
	offBPL    = 392
	offOrder  = 396
	offCSpace = 400
)

// ReadPWG calls page once per page of a PWG raster stream.
// fallback is used when the header has no known paper size.
func ReadPWG(r io.Reader, fallback qpdl.Media, page func(*qpdl.Bitmap) error) error {
	br := bufio.NewReaderSize(r, 1<<16)
	var sync [4]byte
	if _, err := io.ReadFull(br, sync[:]); err != nil {
		return fmt.Errorf("pwg: %w", err)
	}
	if string(sync[:]) != "RaS2" {
		return fmt.Errorf("pwg: not a PWG raster stream (%q)", sync)
	}
	for n := 0; ; n++ {
		h := make([]byte, hdrSize)
		if _, err := io.ReadFull(br, h); err != nil {
			if errors.Is(err, io.EOF) && n > 0 {
				return nil
			}
			return fmt.Errorf("pwg: page %d header: %w", n+1, err)
		}
		b, err := readPage(br, h, fallback)
		if err != nil {
			return fmt.Errorf("pwg: page %d: %w", n+1, err)
		}
		if err := page(b); err != nil {
			return err
		}
	}
}

func readPage(br *bufio.Reader, h []byte, fallback qpdl.Media) (*qpdl.Bitmap, error) {
	u := func(off int) int { return int(binary.BigEndian.Uint32(h[off:])) }
	xres, yres := u(offXRes), u(offYRes)
	w, ht, bpp, bpl, cs := u(offWidth), u(offHeight), u(offBPP), u(offBPL), u(offCSpace)
	if w < 1 || ht < 1 || w > 20000 || ht > 40000 || xres < 72 || yres < 72 || xres > 2400 || yres > 2400 {
		return nil, fmt.Errorf("unreasonable size %dx%d at %dx%d dpi", w, ht, xres, yres)
	}
	if u(offOrder) != 0 || bpl != (w*bpp+7)/8 {
		return nil, fmt.Errorf("unsupported layout (order %d, %d bytes per line)", u(offOrder), bpl)
	}
	invert := false // true when 0 means black
	switch {
	case (bpp == 1 || bpp == 8) && cs == 3: // K
	case (bpp == 1 || bpp == 8 || bpp == 16) && (cs == 18 || cs == 0): // sGray, W
		invert = true
	case (bpp == 24 || bpp == 48) && (cs == 19 || cs == 1 || cs == 20): // sRGB, RGB, AdobeRGB
		invert = true
	default:
		return nil, fmt.Errorf("unsupported pixels (%d bits, colour space %d)", bpp, cs)
	}
	bytesPer := max(1, bpp/8) // RLE unit
	step := bytesPer
	deep := bpp == 16 || bpp == 48

	pw, ph := float64(u(offPageW)), float64(u(offPageH))
	if pw == 0 || ph == 0 {
		pw, ph = float64(w)*72/float64(xres), float64(ht)*72/float64(yres)
	}
	m, landscape, ok := qpdl.MatchPoints(pw, ph)
	if !ok {
		m = fallback
		landscape = pw > ph
	}
	out := qpdl.NewBitmap(m)
	destW, destH := out.W, out.H
	if landscape {
		destW, destH = out.H, out.W
	}

	line := make([]byte, bpl)
	dark := make([]byte, w)
	white := byte(0)
	if invert {
		white = 0xff
	}
	y := 0
	outY := 0
	for y < ht {
		rep, err := br.ReadByte()
		if err != nil {
			return nil, truncated(err)
		}
		if err := unpack(br, line, bytesPer, white); err != nil {
			return nil, err
		}
		for x := range dark {
			var v byte
			switch bpp {
			case 1:
				if line[x>>3]&(0x80>>(x&7)) != 0 {
					v = 255
				}
			case 8:
				v = line[x]
			case 16:
				v = line[x*2]
			default:
				p := line[x*step:]
				k := 1
				if deep {
					k = 2
				}
				v = byte((int(p[0])*299 + int(p[k])*587 + int(p[2*k])*114 + 500) / 1000)
			}
			if invert {
				v = 255 - v
			}
			dark[x] = v
		}
		y = min(ht, y+int(rep)+1)
		// Lines are repeated or skipped so that any resolution lands on 600 dpi.
		for ; outY < destH && outY*yres/qpdl.DPI < y; outY++ {
			for x := 0; x < destW; x++ {
				sx := x
				if xres != qpdl.DPI {
					sx = x * xres / qpdl.DPI
				}
				if sx >= w {
					break
				}
				if d := dark[sx]; d != 0 && black(d, x, outY) {
					if landscape {
						out.Set(out.W-1-outY, x)
					} else {
						out.Pix[outY*out.Stride+x>>3] |= 0x80 >> (x & 7)
					}
				}
			}
		}
	}
	return out, nil
}

func truncated(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// unpack decodes one PackBits-like line of PWG raster.
func unpack(br *bufio.Reader, line []byte, unit int, white byte) error {
	for i := 0; i < len(line); {
		c, err := br.ReadByte()
		if err != nil {
			return truncated(err)
		}
		switch {
		case c == 128: // rest of the line is blank
			for ; i < len(line); i++ {
				line[i] = white
			}
		case c < 128:
			n := (int(c) + 1) * unit
			if i+n > len(line) {
				return errors.New("corrupt line")
			}
			if _, err := io.ReadFull(br, line[i:i+unit]); err != nil {
				return truncated(err)
			}
			for k := unit; k < n; k++ {
				line[i+k] = line[i+k-unit]
			}
			i += n
		default:
			n := (257 - int(c)) * unit
			if i+n > len(line) {
				return errors.New("corrupt line")
			}
			if _, err := io.ReadFull(br, line[i:i+n]); err != nil {
				return truncated(err)
			}
			i += n
		}
	}
	return nil
}
