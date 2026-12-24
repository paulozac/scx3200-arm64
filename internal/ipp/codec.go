// Package ipp is a small IPP/2.0 printer: just enough of RFC 8011 and PWG
// 5100.14 (IPP Everywhere) for Windows' built-in IPP class driver and for CUPS.
package ipp

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

// Value tags.
const (
	tagOperation   = 0x01
	tagJob         = 0x02
	tagEnd         = 0x03
	tagPrinter     = 0x04
	tagUnsupported = 0x05

	tagUnknown    = 0x12
	tagNoValue    = 0x13
	tagInteger    = 0x21
	tagBoolean    = 0x22
	tagEnum       = 0x23
	tagOctets     = 0x30
	tagDateTime   = 0x31
	tagResolution = 0x32
	tagRange      = 0x33
	tagBegCol     = 0x34
	tagEndCol     = 0x37
	tagText       = 0x41
	tagName       = 0x42
	tagKeyword    = 0x44
	tagURI        = 0x45
	tagCharset    = 0x47
	tagLanguage   = 0x48
	tagMime       = 0x49
	tagMember     = 0x4a
)

// Value is one tagged value. Collections keep their members in Col.
type Value struct {
	Tag  byte
	Data []byte
	Col  []Attr
}

// Attr is a named attribute with one or more values.
type Attr struct {
	Name   string
	Values []Value
}

// Group is an attribute group.
type Group struct {
	Tag   byte
	Attrs []Attr
}

// Message is an IPP request or response without its document data.
type Message struct {
	Major, Minor byte
	Code         uint16 // operation or status
	ID           uint32
	Groups       []Group
}

func be32(v int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(v)) }

func str(tag byte, v ...string) []Value {
	out := make([]Value, len(v))
	for i, s := range v {
		out[i] = Value{Tag: tag, Data: []byte(s)}
	}
	return out
}
func keyword(n string, v ...string) Attr { return Attr{n, str(tagKeyword, v...)} }
func text(n string, v ...string) Attr    { return Attr{n, str(tagText, v...)} }
func name(n string, v ...string) Attr    { return Attr{n, str(tagName, v...)} }
func uri(n string, v ...string) Attr     { return Attr{n, str(tagURI, v...)} }
func mime(n string, v ...string) Attr    { return Attr{n, str(tagMime, v...)} }
func ints(tag byte, n string, v ...int) Attr {
	a := Attr{Name: n}
	for _, i := range v {
		a.Values = append(a.Values, Value{Tag: tag, Data: be32(i)})
	}
	return a
}
func integer(n string, v ...int) Attr { return ints(tagInteger, n, v...) }
func enum(n string, v ...int) Attr    { return ints(tagEnum, n, v...) }
func boolean(n string, v bool) Attr {
	b := byte(0)
	if v {
		b = 1
	}
	return Attr{n, []Value{{Tag: tagBoolean, Data: []byte{b}}}}
}
func intRange(n string, lo, hi int) Attr {
	return Attr{n, []Value{{Tag: tagRange, Data: append(be32(lo), be32(hi)...)}}}
}
func resolution(n string, dpi ...int) Attr {
	a := Attr{Name: n}
	for _, d := range dpi {
		a.Values = append(a.Values, Value{Tag: tagResolution, Data: append(append(be32(d), be32(d)...), 3)})
	}
	return a
}
func collection(n string, cols ...[]Attr) Attr {
	a := Attr{Name: n}
	for _, c := range cols {
		a.Values = append(a.Values, Value{Tag: tagBegCol, Col: c})
	}
	return a
}
func outOfBand(n string, tag byte) Attr { return Attr{n, []Value{{Tag: tag}}} }
func dateTime(n string, t time.Time) Attr {
	_, off := t.Zone()
	sign := byte('+')
	if off < 0 {
		sign, off = '-', -off
	}
	d := binary.BigEndian.AppendUint16(nil, uint16(t.Year()))
	d = append(d, byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second()), 0,
		sign, byte(off/3600), byte(off%3600/60))
	return Attr{n, []Value{{Tag: tagDateTime, Data: d}}}
}

// Encode serialises the message.
func (m *Message) Encode() []byte {
	b := []byte{m.Major, m.Minor}
	b = binary.BigEndian.AppendUint16(b, m.Code)
	b = binary.BigEndian.AppendUint32(b, m.ID)
	for _, g := range m.Groups {
		b = append(b, g.Tag)
		for _, a := range g.Attrs {
			b = appendAttr(b, a)
		}
	}
	return append(b, tagEnd)
}

func appendRaw(b []byte, tag byte, n string, data []byte) []byte {
	b = append(b, tag)
	b = binary.BigEndian.AppendUint16(b, uint16(len(n)))
	b = append(b, n...)
	b = binary.BigEndian.AppendUint16(b, uint16(len(data)))
	return append(b, data...)
}

func appendAttr(b []byte, a Attr) []byte {
	n := a.Name
	for _, v := range a.Values {
		b = appendValue(b, n, v)
		n = ""
	}
	return b
}

func appendValue(b []byte, n string, v Value) []byte {
	if v.Tag != tagBegCol {
		return appendRaw(b, v.Tag, n, v.Data)
	}
	b = appendRaw(b, tagBegCol, n, nil)
	for _, m := range v.Col {
		b = appendRaw(b, tagMember, "", []byte(m.Name))
		for _, mv := range m.Values {
			b = appendValue(b, "", mv)
		}
	}
	return appendRaw(b, tagEndCol, "", nil)
}

var errBad = errors.New("ipp: malformed message")

type decoder struct {
	r    *bufio.Reader
	left int // attribute bytes still allowed
}

func (d *decoder) take(n int) ([]byte, error) {
	if d.left -= n; d.left < 0 {
		return nil, errBad
	}
	b := make([]byte, n)
	_, err := io.ReadFull(d.r, b)
	return b, err
}

func (d *decoder) raw() (n string, data []byte, err error) {
	var parts [2][]byte
	for i := range parts {
		l, err := d.take(2)
		if err != nil {
			return "", nil, err
		}
		if parts[i], err = d.take(int(binary.BigEndian.Uint16(l))); err != nil {
			return "", nil, err
		}
	}
	return string(parts[0]), parts[1], nil
}

// Decode reads the message and leaves r at the start of the document data.
func Decode(r *bufio.Reader) (*Message, error) {
	d := &decoder{r, 1 << 20}
	h, err := d.take(8)
	if err != nil {
		return nil, err
	}
	m := &Message{Major: h[0], Minor: h[1], Code: binary.BigEndian.Uint16(h[2:]), ID: binary.BigEndian.Uint32(h[4:])}
	for {
		t, err := d.take(1)
		if err != nil {
			return nil, err
		}
		switch tag := t[0]; {
		case tag == tagEnd:
			return m, nil
		case tag < 0x10:
			m.Groups = append(m.Groups, Group{Tag: tag})
		default:
			if len(m.Groups) == 0 {
				return nil, errBad
			}
			n, data, err := d.raw()
			if err != nil {
				return nil, err
			}
			v := Value{Tag: tag, Data: data}
			if tag == tagBegCol {
				if v.Col, err = d.col(0); err != nil {
					return nil, err
				}
			}
			g := &m.Groups[len(m.Groups)-1]
			if n != "" {
				g.Attrs = append(g.Attrs, Attr{n, []Value{v}})
			} else if len(g.Attrs) > 0 {
				a := &g.Attrs[len(g.Attrs)-1]
				a.Values = append(a.Values, v)
			} else {
				return nil, errBad
			}
		}
	}
}

func (d *decoder) col(depth int) (out []Attr, err error) {
	if depth > 8 {
		return nil, errBad
	}
	for {
		t, err := d.take(1)
		if err != nil {
			return nil, err
		}
		_, data, err := d.raw()
		if err != nil {
			return nil, err
		}
		switch t[0] {
		case tagEndCol:
			return out, nil
		case tagMember:
			out = append(out, Attr{Name: string(data)})
		default:
			if len(out) == 0 {
				return nil, errBad
			}
			v := Value{Tag: t[0], Data: data}
			if t[0] == tagBegCol {
				if v.Col, err = d.col(depth + 1); err != nil {
					return nil, err
				}
			}
			a := &out[len(out)-1]
			a.Values = append(a.Values, v)
		}
	}
}

func find(attrs []Attr, n string) *Attr {
	for i := range attrs {
		if attrs[i].Name == n && len(attrs[i].Values) > 0 {
			return &attrs[i]
		}
	}
	return nil
}

func (m *Message) group(tag byte) []Attr {
	for _, g := range m.Groups {
		if g.Tag == tag {
			return g.Attrs
		}
	}
	return nil
}

func (m *Message) opString(n string) string {
	if a := find(m.group(tagOperation), n); a != nil {
		return string(a.Values[0].Data)
	}
	return ""
}

func (m *Message) opInt(n string) int { return attrInt(find(m.group(tagOperation), n)) }

func attrInt(a *Attr) int {
	if a == nil || len(a.Values[0].Data) != 4 {
		return 0
	}
	return int(int32(binary.BigEndian.Uint32(a.Values[0].Data)))
}
