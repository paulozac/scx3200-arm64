package raster

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"

	"scx3200/internal/qpdl"
)

func pwgPage(w, h, bpp, cs, pw, ph, res int, line func(y int) []byte) []byte {
	hd := make([]byte, hdrSize)
	u := func(o, v int) { binary.BigEndian.PutUint32(hd[o:], uint32(v)) }
	u(offXRes, res)
	u(offYRes, res)
	u(offPageW, pw)
	u(offPageH, ph)
	u(offWidth, w)
	u(offHeight, h)
	u(offBPP, bpp)
	u(offBPL, (w*bpp+7)/8)
	u(offCSpace, cs)
	out := hd
	for y := 0; y < h; y++ {
		out = append(out, 0)
		unit := max(1, bpp/8)
		for l := line(y); len(l) > 0; {
			n := min(len(l)/unit, 100)
			if n == 1 {
				out = append(out, 0)
			} else {
				out = append(out, byte(257-n))
			}
			out = append(out, l[:n*unit]...)
			l = l[n*unit:]
		}
	}
	return out
}

func count(b *qpdl.Bitmap, x0, y0, x1, y1 int) (n int) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if b.Pix[y*b.Stride+x>>3]&(0x80>>(x&7)) != 0 {
				n++
			}
		}
	}
	return
}

// The same picture (black square in the top left quarter) must come out the
// same in every pixel type.
func TestPixelTypes(t *testing.T) {
	a4, _ := qpdl.ByName("A4")
	const w, h = 1240, 1754 // A4 at 150 dpi
	inSq := func(x, y int) bool { return x >= 200 && x < 400 && y >= 300 && y < 500 }
	for _, c := range []struct{ bpp, cs int }{{1, 3}, {8, 3}, {8, 18}, {24, 19}, {16, 18}, {48, 19}} {
		data := append([]byte("RaS2"), pwgPage(w, h, c.bpp, c.cs, 595, 842, 150, func(y int) []byte {
			l := make([]byte, (w*c.bpp+7)/8)
			for x := 0; x < w; x++ {
				ink := inSq(x, y)
				if c.bpp == 1 {
					if ink {
						l[x>>3] |= 0x80 >> (x & 7)
					}
					continue
				}
				v := byte(0)
				if ink == (c.cs == 3) {
					v = 255
				}
				for k := 0; k < c.bpp/8; k++ {
					l[x*c.bpp/8+k] = v
				}
			}
			return l
		})...)
		n := 0
		err := ReadPWG(bytes.NewReader(data), a4, func(b *qpdl.Bitmap) error {
			n++
			if got, all := count(b, 800, 1200, 1600, 2000), count(b, 0, 0, b.W, b.H); got != 640000 || all != got {
				t.Errorf("%v: %d inked in square, %d in page", c, got, all)
			}
			return nil
		})
		if err != nil || n != 1 {
			t.Fatalf("%v: %v pages %d", c, err, n)
		}
	}
}

func TestBadStreams(t *testing.T) {
	a4 := qpdl.Medias[0]
	nop := func(*qpdl.Bitmap) error { return nil }
	good := append([]byte("RaS2"), pwgPage(80, 50, 8, 18, 595, 842, 600, func(int) []byte { return make([]byte, 80) })...)
	for i, d := range [][]byte{nil, []byte("%PDF-1.7"), good[:900], good[:len(good)-7], append(bytes.Clone(good), 1, 2, 3)} {
		if ReadPWG(bytes.NewReader(d), a4, nop) == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestLandscape(t *testing.T) {
	// ink along the top edge of a landscape page must be on the right edge of the sheet
	data := append([]byte("RaS2"), pwgPage(1754, 1240, 8, 18, 842, 595, 150, func(y int) []byte {
		return bytes.Repeat([]byte{map[bool]byte{true: 0, false: 255}[y < 100]}, 1754)
	})...)
	ReadPWG(bytes.NewReader(data), qpdl.Medias[0], func(b *qpdl.Bitmap) error {
		if l, r := count(b, 0, 0, b.W/2, b.H), count(b, b.W-390, 0, b.W, 7000); l != 0 || r != 390*7000 {
			t.Errorf("left %d right %d", l, r)
		}
		return nil
	})
}

func TestTone(t *testing.T) {
	prev := -1
	for d := 0; d < 256; d++ {
		n := 0
		for i := 0; i < tile*tile; i++ {
			if black(uint8(d), i%tile, i/tile) {
				n++
			}
		}
		if n < prev {
			t.Fatal("tone curve goes down")
		}
		if (d == 0 && n != 0) || (d == 255 && n != 64) || (d == 128 && (n < 30 || n > 34)) {
			t.Errorf("darkness %d inks %d of 64", d, n)
		}
		prev = n
	}
}

func TestImageTurns(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 300, 200))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := 0; y < 50; y++ {
		for x := 0; x < 50; x++ {
			img.SetGray(x, y, color.Gray{})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	b, err := ReadImage(&buf, qpdl.Medias[0])
	if err != nil {
		t.Fatal(err)
	}
	// top left corner of the picture goes to the top right after a clockwise turn
	if a, c := count(b, b.W/2, 0, b.W, b.H/2), count(b, 0, 0, b.W, b.H); a == 0 || a != c {
		t.Errorf("top right %d, all %d", a, c)
	}
}
