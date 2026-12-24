// Package qpdl turns 1-bit page bitmaps into the QPDL/SPL2 stream that the
// Samsung SCX-3200 understands.
//
// The format was not documented by Samsung. This package is a Go port of the
// relevant parts of SpliX (https://github.com/OpenPrinting/splix), (C)
// 2006-2008 Aurélien Croc (AP²C) and contributors, GPL v2. The parameters
// (QPDL version 3, compression 0x11, 128-line bands) are the ones in SpliX's
// own SCX-3200 entry.
package qpdl

import "math"

// DPI is the only engine resolution used by this driver.
const DPI = 600

// Hard margins of the engine, in points (SpliX: HWMargins 10.75 15 10.75 15).
const (
	MarginXPt = 10.75
	MarginYPt = 15.0
)

// Media is a paper size known to the printer language.
type Media struct {
	Code     byte   // paper code in the QPDL page header
	Name     string // short name
	PWG      string // PWG 5101.1 self-describing name
	WPt, HPt int    // size in points, rounded as in the SpliX PPD
	W, H     int    // size in hundredths of a millimetre, as IPP wants it
}

// Medias lists the sizes that fit through an A4/Legal wide paper path.
var Medias = []Media{
	{2, "A4", "iso_a4_210x297mm", 595, 842, 21000, 29700},
	{0, "Letter", "na_letter_8.5x11in", 612, 792, 21590, 27940},
	{1, "Legal", "na_legal_8.5x14in", 612, 1008, 21590, 35560},
	{28, "Oficio", "na_oficio_8.5x13.4in", 612, 972, 21590, 34036},
	{24, "Folio", "om_folio_210x330mm", 595, 935, 21000, 33000},
	{3, "Executive", "na_executive_7.25x10.5in", 522, 756, 18415, 26670},
	{11, "B5", "jis_b5_182x257mm", 516, 729, 18200, 25700},
	{16, "A5", "iso_a5_148x210mm", 420, 595, 14800, 21000},
	{17, "A6", "iso_a6_105x148mm", 297, 420, 10500, 14800},
	{6, "Env10", "na_number-10_4.125x9.5in", 297, 684, 10477, 24130},
	{9, "DL", "iso_dl_110x220mm", 312, 624, 11000, 22000},
	{8, "C5", "iso_c5_162x229mm", 459, 649, 16200, 22900},
	{23, "C6", "iso_c6_114x162mm", 323, 459, 11400, 16200},
	{7, "Monarch", "na_monarch_3.875x7.5in", 279, 540, 9842, 19050},
}

func toPx(pt float64) int { return int(math.Ceil(pt * DPI / 72)) }

// PixelSize returns the full-page bitmap size for m; the width is a multiple of 8.
func (m Media) PixelSize() (w, h int) {
	return (toPx(float64(m.WPt)) + 7) &^ 7, toPx(float64(m.HPt))
}

// MatchPoints finds the media closest to the given size. landscape tells that
// the sides had to be swapped. ok is false when nothing is within ~3 mm.
func MatchPoints(w, h float64) (m Media, landscape, ok bool) {
	best := 9.0
	for _, c := range Medias {
		d := math.Max(math.Abs(w-float64(c.WPt)), math.Abs(h-float64(c.HPt)))
		if d < best {
			best, m, landscape, ok = d, c, false, true
		}
		d = math.Max(math.Abs(h-float64(c.WPt)), math.Abs(w-float64(c.HPt)))
		if d < best {
			best, m, landscape, ok = d, c, true, true
		}
	}
	return
}

// ByName finds a media by short or PWG name.
func ByName(n string) (Media, bool) {
	for _, c := range Medias {
		if c.PWG == n || equalFold(c.Name, n) {
			return c, true
		}
	}
	return Media{}, false
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i]|0x20 != b[i]|0x20 {
			return false
		}
	}
	return true
}
