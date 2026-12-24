package raster

import "scx3200/internal/qpdl"

// TestPage draws a frame at the edge of the printable area, a centimetre
// ruler, a tone ramp, fine lines and a solid arrow that points to the top.
func TestPage(m qpdl.Media) *qpdl.Bitmap {
	b := qpdl.NewBitmap(m)
	box := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				b.Set(x, y)
			}
		}
	}
	const mx, my = 104, 132 // just inside the hard margins
	r, d := b.W-mx, b.H-my
	box(mx, my, r, my+4)
	box(mx, d-4, r, d)
	box(mx, my, mx+4, d)
	box(r-4, my, r, d)
	cx := b.W / 2
	for y := 0; y < 400; y++ { // arrow
		box(cx-y*3/5, 400+y, cx+y*3/5, 401+y)
	}
	box(cx-90, 800, cx+90, 1200)
	for cm := 0; ; cm++ { // ruler
		x := 400 + cm*qpdl.DPI*100/254
		if x > b.W-400 {
			break
		}
		h := 60
		if cm%5 == 0 {
			h = 120
		}
		box(x, 1400, x+4, 1400+h)
	}
	w := (b.W - 800) / 16
	for i := 0; i < 16; i++ { // tones, white to black
		dark := uint8(i * 17)
		for y := 1700; y < 2100; y++ {
			for x := 400 + i*w; x < 400+(i+1)*w; x++ {
				if dark > 0 && black(dark, x, y) {
					b.Set(x, y)
				}
			}
		}
	}
	for i := 0; i < 8; i++ { // line pairs of 1 to 8 pixels
		for x, k := 400+i*w*2, 0; x < 400+(i+1)*w*2-60; x, k = x+i+1, k+1 {
			if k%2 == 0 {
				box(x, 2300, x+i+1, 2700)
			}
		}
	}
	return b
}
