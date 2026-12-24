package scan_test

import (
	"bytes"
	"context"
	"image/jpeg"
	"image/png"
	"net"
	"testing"

	"scx3200/internal/fakescan"
	"scx3200/internal/scan"
)

func open(t *testing.T, d *fakescan.Device) *scan.Scanner {
	a, b := net.Pipe()
	go d.Serve(b)
	s, err := scan.Open(fakescan.Conn{Conn: a})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestModes(t *testing.T) {
	for _, planar := range []bool{true, false} {
		for _, mode := range []scan.Mode{scan.Color, scan.Gray, scan.Lineart} {
			d := &fakescan.Device{Planar: planar, Busy: 3}
			s := open(t, d)
			if s.Info.Model != "SCX-3200 Series" || len(s.Info.DPIs) != 7 {
				t.Fatalf("%+v", s.Info)
			}
			img, err := s.Scan(context.Background(), scan.Params{DPI: 150, Mode: mode}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if d.Release != 1 || d.Aborts != 0 {
				t.Errorf("release %d abort %d", d.Release, d.Aborts)
			}
			for y := 0; y < img.H-30; y += 7 {
				for x := 0; x < img.W; x += 11 {
					switch mode {
					case scan.Color:
						for c := 0; c < 3; c++ {
							if g := img.Pix[y*img.Stride+x*3+c]; g != fakescan.Pixel(x, y, c) {
								t.Fatalf("planar %v: pixel %d,%d,%d = %d", planar, x, y, c, g)
							}
						}
					case scan.Gray:
						if img.Pix[y*img.Stride+x] != fakescan.Pixel(x, y, 0) {
							t.Fatalf("gray pixel %d,%d", x, y)
						}
					case scan.Lineart:
						if (img.Pix[y*img.Stride+x/8]>>(7-x%8)&1 == 1) != (fakescan.Pixel(x, y, 0) < 128) {
							t.Fatalf("lineart pixel %d,%d", x, y)
						}
					}
				}
			}
			for _, f := range []string{"jpeg", "png", "pdf"} {
				b, err := img.Encode(f)
				if err != nil {
					t.Fatal(err)
				}
				switch f {
				case "jpeg":
					_, err = jpeg.Decode(bytes.NewReader(b))
				case "png":
					_, err = png.Decode(bytes.NewReader(b))
				}
				if err != nil {
					t.Errorf("%s: %v", f, err)
				}
			}
		}
	}
}

func TestCancel(t *testing.T) {
	d := &fakescan.Device{Planar: true}
	s := open(t, d)
	ctx, stop := context.WithCancel(context.Background())
	_, err := s.Scan(ctx, scan.Params{DPI: 75, Mode: scan.Gray}, func(float64) { stop() })
	if err == nil || d.Aborts != 1 || d.Release != 1 {
		t.Errorf("err %v aborts %d releases %d", err, d.Aborts, d.Release)
	}
	// the session is still usable
	if _, err = s.Scan(context.Background(), scan.Params{DPI: 75, Mode: scan.Gray}, nil); err != nil {
		t.Error(err)
	}
}
