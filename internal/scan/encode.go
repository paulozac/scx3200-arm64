package scan

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
)

// Std gives the picture as an image.Image.
func (m *Image) Std() image.Image {
	r := image.Rect(0, 0, m.W, m.H)
	switch m.Mode {
	case Gray:
		return &image.Gray{Pix: m.Pix, Stride: m.Stride, Rect: r}
	case Lineart:
		p := image.NewPaletted(r, color.Palette{color.White, color.Black})
		for y := 0; y < m.H; y++ {
			for x := 0; x < m.W; x++ {
				p.Pix[y*p.Stride+x] = m.Pix[y*m.Stride+x>>3] >> (7 - x&7) & 1
			}
		}
		return p
	}
	out := image.NewRGBA(r)
	for i, j := 0, 0; i+2 < len(m.Pix); i, j = i+3, j+4 {
		out.Pix[j], out.Pix[j+1], out.Pix[j+2], out.Pix[j+3] = m.Pix[i], m.Pix[i+1], m.Pix[i+2], 255
	}
	return out
}

// Encode writes the picture as "jpeg", "png" or "pdf", with its resolution.
func (m *Image) Encode(format string) ([]byte, error) {
	var b bytes.Buffer
	switch format {
	case "png":
		if err := png.Encode(&b, m.Std()); err != nil {
			return nil, err
		}
		// pHYs goes right after IHDR (8 + 25 bytes).
		ppm := uint32(math.Round(float64(m.DPI) / 0.0254))
		c := append([]byte("pHYs"), 0, 0, 0, 0, 0, 0, 0, 0, 1)
		binary.BigEndian.PutUint32(c[4:], ppm)
		binary.BigEndian.PutUint32(c[8:], ppm)
		out := append([]byte{}, b.Bytes()[:33]...)
		out = append(out, 0, 0, 0, 9)
		out = append(out, c...)
		out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(c))
		return append(out, b.Bytes()[33:]...), nil
	case "jpeg", "pdf":
		if err := jpeg.Encode(&b, m.Std(), &jpeg.Options{Quality: 88}); err != nil {
			return nil, err
		}
		app0 := []byte{0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 1, byte(m.DPI >> 8), byte(m.DPI), byte(m.DPI >> 8), byte(m.DPI), 0, 0}
		out := append(append([]byte{0xff, 0xd8}, app0...), b.Bytes()[2:]...)
		if format == "pdf" {
			return m.pdf(out), nil
		}
		return out, nil
	}
	return nil, fmt.Errorf("format %q is not supported", format)
}

func (m *Image) pdf(jpg []byte) []byte {
	var b bytes.Buffer
	var at []int
	obj := func(s string, stream []byte) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\n", len(at), s)
		if stream != nil {
			b.WriteString("stream\n")
			b.Write(stream)
			b.WriteString("\nendstream\n")
		}
		b.WriteString("endobj\n")
	}
	w, h := float64(m.W)*72/float64(m.DPI), float64(m.H)*72/float64(m.DPI)
	cs := "DeviceRGB"
	if m.Mode == Gray {
		cs = "DeviceGray"
	}
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	obj("<</Type/Catalog/Pages 2 0 R>>", nil)
	obj("<</Type/Pages/Kids[3 0 R]/Count 1>>", nil)
	obj(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 %.2f %.2f]/Resources<</XObject<</I 4 0 R>>>>/Contents 5 0 R>>", w, h), nil)
	obj(fmt.Sprintf("<</Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/%s/BitsPerComponent 8/Filter/DCTDecode/Length %d>>", m.W, m.H, cs, len(jpg)), jpg)
	c := fmt.Sprintf("q %.2f 0 0 %.2f 0 0 cm /I Do Q", w, h)
	obj(fmt.Sprintf("<</Length %d>>", len(c)), []byte(c))
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, x)
	return b.Bytes()
}
