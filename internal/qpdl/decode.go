package qpdl

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// Decoded is one page read back from a QPDL stream.
type Decoded struct {
	Code   byte
	Copies int
	W, H   int // printable bitmap
	Pix    []byte
	Bands  int
}

// Decode reads a job produced by Writer (or by SpliX for the same model) and
// checks every length and checksum. It exists for tests and for "scx3200 decode".
func Decode(b []byte) (header string, pages []*Decoded, err error) {
	marker := []byte("LANGUAGE = QPDL\n")
	i := bytes.Index(b, marker)
	if i < 0 {
		return "", nil, fmt.Errorf("no PJL QPDL header")
	}
	i += len(marker)
	header, b = string(b[:i]), b[i:]
	var p *Decoded
	need := func(n int) error {
		if len(b) < n {
			return fmt.Errorf("truncated stream")
		}
		return nil
	}
	for len(b) > 0 {
		switch b[0] {
		case 0:
			if err = need(17); err != nil {
				return
			}
			p = &Decoded{Code: b[4], Copies: int(b[2])<<8 | int(b[3])}
			b = b[17:]
		case 0x0c:
			if err = need(11); err != nil {
				return
			}
			nr, w, h := int(b[1]), int(b[2])<<8|int(b[3]), int(b[4])<<8|int(b[5])
			comp, size := b[6], int(binary.BigEndian.Uint32(b[7:]))
			b = b[11:]
			if err = need(size); err != nil {
				return
			}
			if p == nil || size < 8 || comp != compression {
				return header, pages, fmt.Errorf("bad band %d (compression %#x)", nr, comp)
			}
			rec := b[:size]
			b = b[size:]
			sum := uint32(0)
			for _, v := range rec[:size-4] {
				sum += uint32(v)
			}
			if sum != binary.BigEndian.Uint32(rec[size-4:]) {
				return header, pages, fmt.Errorf("band %d: bad checksum", nr)
			}
			stride := w / 8
			raw, e := decompress11(rec[4:size-4], stride*h)
			if e != nil {
				return header, pages, fmt.Errorf("band %d: %w", nr, e)
			}
			if need := (nr + 1) * h * stride; len(p.Pix) < need {
				p.Pix = append(p.Pix, make([]byte, need-len(p.Pix))...)
			}
			for y := 0; y < h; y++ {
				for x := 0; x < stride; x++ {
					p.Pix[(nr*h+y)*stride+x] = ^raw[x*h+y]
				}
			}
			p.W, p.H = w, (nr+1)*h
			p.Bands++
		case 1:
			if err = need(3); err != nil {
				return
			}
			if p == nil {
				return header, pages, fmt.Errorf("page end without a page")
			}
			pages = append(pages, p)
			p = nil
			b = b[3:]
		case '\t', 0x1b:
			return header, pages, nil
		default:
			return header, pages, fmt.Errorf("unknown record %#x", b[0])
		}
	}
	return header, pages, fmt.Errorf("no end of job")
}
