package qpdl

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
)

const (
	bandHeight  = 128
	compression = 0x11
	uel         = "\x1b%-12345X"
)

// Bitmap is a full page (margins included) at 600 dpi, 1 = black, MSB first.
type Bitmap struct {
	Media  Media
	W, H   int // pixels; W is a multiple of 8
	Stride int
	Pix    []byte
}

// NewBitmap returns a blank page.
func NewBitmap(m Media) *Bitmap {
	w, h := m.PixelSize()
	return &Bitmap{Media: m, W: w, H: h, Stride: w / 8, Pix: make([]byte, w/8*h)}
}

// Set blackens one pixel; out of range is ignored.
func (b *Bitmap) Set(x, y int) {
	if x >= 0 && y >= 0 && x < b.W && y < b.H {
		b.Pix[y*b.Stride+x>>3] |= 0x80 >> (x & 7)
	}
}

// Rotate180 turns the page upside down in place.
func (b *Bitmap) Rotate180() {
	rev := func(v byte) byte {
		v = v>>4 | v<<4
		v = v>>2&0x33 | v<<2&0xcc
		return v>>1&0x55 | v<<1&0xaa
	}
	for i, j := 0, len(b.Pix)-1; i <= j; i, j = i+1, j-1 {
		b.Pix[i], b.Pix[j] = rev(b.Pix[j]), rev(b.Pix[i])
	}
}

// Job holds what goes in the PJL header.
type Job struct {
	User, Title string
	Date        time.Time
	Manual      bool // manual feed slot
	Copies      int
}

// Writer emits one print job.
type Writer struct {
	w       io.Writer
	job     Job
	started bool
}

func NewWriter(w io.Writer, job Job) *Writer {
	if job.Copies < 1 {
		job.Copies = 1
	}
	if job.Date.IsZero() {
		job.Date = time.Now()
	}
	return &Writer{w: w, job: job}
}

// pjl strips everything that could break out of a quoted PJL string.
func pjl(s, def string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || r == '"' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		s = def
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

func (w *Writer) header() error {
	var b strings.Builder
	b.WriteString(uel)
	fmt.Fprintf(&b, "@PJL DEFAULT SERVICEDATE=%s\n", w.job.Date.Format("20060102"))
	fmt.Fprintf(&b, "@PJL SET USERNAME=\"%s\"\n", pjl(w.job.User, "user"))
	fmt.Fprintf(&b, "@PJL SET JOBNAME=\"%s\"\n", pjl(w.job.Title, "print"))
	b.WriteString("@PJL DEFAULT POWERSAVE=ON\n@PJL DEFAULT POWERSAVETIME=5\n")
	b.WriteString("@PJL SET JAMRECOVERY=OFF\n")
	b.WriteString("@PJL SET DUPLEX=OFF\n")
	b.WriteString("@PJL SET PAPERTYPE=OFF\n")
	b.WriteString("@PJL SET ALTITUDE=LOW\n")
	b.WriteString("@PJL SET DENSITY=3\n")
	b.WriteString("@PJL SET RET=NORMAL\n")
	b.WriteString("@PJL ENTER LANGUAGE = QPDL\n")
	_, err := io.WriteString(w.w, b.String())
	return err
}

// Page sends one page.
func (w *Writer) Page(p *Bitmap) error {
	if !w.started {
		if err := w.header(); err != nil {
			return err
		}
		w.started = true
	}
	var out bytes.Buffer
	m := p.Media
	aw := int(math.Ceil(300 * float64(m.WPt) / 72))
	ah := int(math.Ceil(300 * float64(m.HPt) / 72))
	src := byte(1)
	if w.job.Manual {
		src = 2
	}
	c := w.job.Copies
	out.Write([]byte{
		0, DPI / 100, byte(c >> 8), byte(c), m.Code,
		byte(aw >> 8), byte(aw), byte(ah >> 8), byte(ah),
		src, 0, 1, 0, 0, 3, 1, DPI / 100,
	})
	encodeBands(&out, p)
	out.Write([]byte{1, byte(c >> 8), byte(c)})
	_, err := w.w.Write(out.Bytes())
	return err
}

func encodeBands(out *bytes.Buffer, p *Bitmap) {
	mx := (toPx(MarginXPt) + 7) / 8 // bytes cut on the left
	my := toPx(MarginYPt)           // lines cut on top
	band := make([]byte, p.Stride*bandHeight)
	for nr, top := 0, my; top < p.H; nr, top = nr+1, top+bandHeight {
		// Bytes go column by column, inverted. An empty band is skipped.
		clear(band)
		empty := true
		for y := 0; y < bandHeight && top+y < p.H; y++ {
			line := p.Pix[(top+y)*p.Stride:][:p.Stride]
			for x, v := range line[mx:] {
				if v != 0 {
					band[x*bandHeight+y] = v
					empty = false
				}
			}
		}
		if empty {
			continue
		}
		for i := range band {
			band[i] = ^band[i]
		}
		data := compress11(band)
		sum := uint32(0xef + 0xcd + 0xab + 0x09)
		for _, v := range data {
			sum += uint32(v)
		}
		out.Write([]byte{0x0c, byte(nr), byte(p.W >> 8), byte(p.W), 0, bandHeight, compression})
		out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data)+8)))
		out.Write([]byte{0xef, 0xcd, 0xab, 0x09})
		out.Write(data)
		out.Write(binary.BigEndian.AppendUint32(nil, sum))
	}
}

// Close ends the job. A job with no pages sends nothing at all.
func (w *Writer) Close() error {
	if !w.started {
		return nil
	}
	_, err := io.WriteString(w.w, "\t"+uel)
	return err
}

// Abort resynchronises the printer after a job was cut short.
func Abort(w io.Writer) { io.WriteString(w, "\t"+uel) }
