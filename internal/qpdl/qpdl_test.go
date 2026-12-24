package qpdl

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// testPage mixes text-like strokes, a dither ramp, noise and blank bands.
func testPage(m Media, seed int64) *Bitmap {
	r := rand.New(rand.NewSource(seed))
	b := NewBitmap(m)
	for i := 0; i < 400; i++ {
		x, y, w, h := r.Intn(b.W), r.Intn(b.H/3), r.Intn(200), 1+r.Intn(12)
		for dy := 0; dy < h; dy++ {
			for dx := 0; dx < w; dx++ {
				b.Set(x+dx, y+dy)
			}
		}
	}
	for y := b.H / 2; y < b.H/2+500; y++ {
		for x := 300; x < b.W-300; x++ {
			if (x*7+y*13)%64 < (x-300)*64/(b.W-600) {
				b.Set(x, y)
			}
		}
	}
	for x := 0; x < b.W; x++ { // edges of the page
		b.Set(x, b.H-1)
		b.Set(x, 125)
	}
	return b
}

func TestCompressRoundTrip(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 60; n++ {
		d := make([]byte, 1+r.Intn(90000))
		switch n % 3 {
		case 0:
			r.Read(d) // incompressible: SpliX would drop this band
		case 1:
			for i := range d {
				d[i] = byte(i / 37 % 5)
			}
		}
		got, err := decompress11(compress11(d), len(d))
		if err != nil || !bytes.Equal(got, d) {
			t.Fatalf("case %d (%d bytes): %v", n, len(d), err)
		}
	}
}

func TestDecodeMatchesPage(t *testing.T) {
	for _, m := range Medias {
		p := testPage(m, 7)
		var buf bytes.Buffer
		w := NewWriter(&buf, Job{User: "a\"b\n@PJL", Copies: 2})
		for i := 0; i < 2; i++ {
			if err := w.Page(p); err != nil {
				t.Fatal(err)
			}
		}
		w.Close()
		_, pages, err := Decode(buf.Bytes())
		if err != nil || len(pages) != 2 {
			t.Fatalf("%s: %d pages, %v", m.Name, len(pages), err)
		}
		d := pages[1]
		if d.Copies != 2 || d.Code != m.Code {
			t.Fatalf("%s: bad header %+v", m.Name, d.Code)
		}
		mx, my := (toPx(MarginXPt)+7)/8, toPx(MarginYPt)
		for y := my; y < p.H; y++ {
			want := p.Pix[y*p.Stride+mx : (y+1)*p.Stride]
			got := d.Pix[(y-my)*d.W/8:][:len(want)]
			if !bytes.Equal(want, got) {
				t.Fatalf("%s: line %d differs", m.Name, y)
			}
		}
	}
}

// cupsRaster writes the page the way CUPS would hand it to SpliX.
func cupsRaster(p *Bitmap) []byte {
	h := make([]byte, 1796)
	u := func(off, v int) { binary.BigEndian.PutUint32(h[off:], uint32(v)) }
	u(276, DPI)
	u(280, DPI)
	u(340, 1)
	u(352, p.Media.WPt)
	u(356, p.Media.HPt)
	u(372, p.W)
	u(376, p.H)
	u(384, 1)
	u(388, 1)
	u(392, p.Stride)
	u(400, 3)
	u(404, compression)
	u(420, 1)
	return append(append([]byte("RaS3"), h...), p.Pix...)
}

// TestAgainstSpliX compares the output byte for byte with the real SpliX
// filter. Set SPLIX_FILTER and SPLIX_PPD to run it.
func TestAgainstSpliX(t *testing.T) {
	filter, ppd := os.Getenv("SPLIX_FILTER"), os.Getenv("SPLIX_PPD")
	if filter == "" || ppd == "" {
		t.Skip("SPLIX_FILTER / SPLIX_PPD not set")
	}
	names := map[string]string{"A4": "A4", "Letter": "Letter", "Legal": "Legal", "Oficio": "Oficio", "Folio": "Folio",
		"Executive": "Executive", "B5": "B5", "A5": "A5", "A6": "A6", "Env10": "Env10", "DL": "DL", "C5": "C5", "C6": "C6", "Monarch": "Monarch"}
	for _, m := range Medias {
		p := testPage(m, 3)
		in := filepath.Join(t.TempDir(), "in.ras")
		os.WriteFile(in, cupsRaster(p), 0o600)
		f, _ := os.Open(in)
		cmd := exec.Command(filter, "1", "user", "print", "1", "PageSize="+names[m.Name])
		cmd.Env = append(os.Environ(), "PPD="+ppd)
		cmd.Stdin = f
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		want, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v\n%s", err, stderr.String())
		}
		var buf bytes.Buffer
		w := NewWriter(&buf, Job{User: "user", Title: "print", Date: time.Now()})
		w.Page(p)
		w.Close()
		if !bytes.Equal(want, buf.Bytes()) {
			i := 0
			for i < len(want) && i < buf.Len() && want[i] == buf.Bytes()[i] {
				i++
			}
			t.Errorf("%s: differs at byte %d (SpliX %d bytes, ours %d)\nSpliX: %q\nours:  %q\n%s", m.Name, i, len(want), buf.Len(),
				want[max(0, i-60):min(len(want), i+60)], buf.Bytes()[max(0, i-60):min(buf.Len(), i+60)], stderr.String())
			continue
		}
		t.Logf("%s: identical, %d bytes", m.Name, len(want))
	}
}
