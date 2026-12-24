// Package raster turns what Windows sends (PWG raster, JPEG, PNG) into 1-bit pages.
package raster

import (
	"math"
	"sort"
)

const tile = 8

// screen is a 45 degree clustered-dot threshold tile, about 106 lines per
// inch at 600 dpi. Laser engines hold clustered dots better than single ones.
var screen = func() (t [tile][tile]uint8) {
	type px struct {
		v    float64
		x, y int
	}
	var all []px
	for y := 0; y < tile; y++ {
		for x := 0; x < tile; x++ {
			a, b := float64(x)+0.35, float64(y)+0.2 // offset breaks ties
			v := math.Cos(2*math.Pi*(a+b)/tile) + math.Cos(2*math.Pi*(a-b)/tile)
			all = append(all, px{v, x, y})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].v > all[j].v })
	for i, p := range all {
		// 2..254: pure white stays white, pure black stays solid.
		t[p.y][p.x] = uint8(2 + i*252/(len(all)-1))
	}
	return
}()

// black tells if a pixel of the given darkness (0 white, 255 black) is inked.
func black(dark uint8, x, y int) bool { return tone[dark] >= screen[y%tile][x%tile] }

// tone keeps the darkest greys apart. On a photo of the test page printed by a
// real SCX-3200 (0.1.0, no correction) every grey from about 2/3 up came out
// solid. The owner is happy with the lighter ones, so those stay as they are.
var tone = func() (t [256]uint8) {
	p := [][2]float64{{0, 0}, {136, 136}, {153, 144}, {170, 151}, {187, 157}, {204, 163}, {221, 170}, {238, 182}, {255, 255}}
	for k := 1; k < len(p); k++ {
		a, b := p[k-1], p[k]
		for d := a[0]; d <= b[0]; d++ {
			t[int(d)] = uint8(math.Round(a[1] + (b[1]-a[1])*(d-a[0])/(b[0]-a[0])))
		}
	}
	return
}()
