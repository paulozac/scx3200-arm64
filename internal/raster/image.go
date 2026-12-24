package raster

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"

	"scx3200/internal/qpdl"
)

// ReadImage places a JPEG or PNG on one page: as large as the printable area
// allows, centred, turned when that fits better.
func ReadImage(r io.Reader, m qpdl.Media) (*qpdl.Bitmap, error) {
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("image: %w", err)
	}
	b := img.Bounds()
	iw, ih := b.Dx(), b.Dy()
	out := qpdl.NewBitmap(m)
	mx := int(math.Ceil(qpdl.MarginXPt*qpdl.DPI/72)) + 8
	my := int(math.Ceil(qpdl.MarginYPt * qpdl.DPI / 72))
	aw, ah := out.W-2*mx, out.H-2*my
	turn := (iw > ih) != (aw > ah)
	if turn {
		iw, ih = ih, iw
	}
	scale := math.Min(float64(aw)/float64(iw), float64(ah)/float64(ih))
	ow, oh := int(float64(iw)*scale), int(float64(ih)*scale)
	x0, y0 := mx+(aw-ow)/2, my+(ah-oh)/2

	gray := make([]uint8, b.Dx()*b.Dy())
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			lum := (r*299 + g*587 + bl*114) / 1000
			lum += 0xffff - a // over white; values are premultiplied
			gray[y*b.Dx()+x] = uint8(255 - min(lum, 0xffff)>>8)
		}
	}
	at := func(x, y int) float64 {
		x, y = min(max(x, 0), iw-1), min(max(y, 0), ih-1)
		return float64(gray[y*b.Dx()+x])
	}
	if turn {
		at = func(x, y int) float64 { // 90 degrees clockwise
			x, y = min(max(x, 0), iw-1), min(max(y, 0), ih-1)
			return float64(gray[(b.Dy()-1-x)*b.Dx()+y])
		}
	}
	for y := 0; y < oh; y++ {
		fy := (float64(y)+0.5)/scale - 0.5
		sy := int(math.Floor(fy))
		ty := fy - float64(sy)
		for x := 0; x < ow; x++ {
			fx := (float64(x)+0.5)/scale - 0.5
			sx := int(math.Floor(fx))
			tx := fx - float64(sx)
			v := (at(sx, sy)*(1-tx)+at(sx+1, sy)*tx)*(1-ty) + (at(sx, sy+1)*(1-tx)+at(sx+1, sy+1)*tx)*ty
			if d := uint8(v + 0.5); d != 0 && black(d, x0+x, y0+y) {
				out.Set(x0+x, y0+y)
			}
		}
	}
	return out, nil
}
