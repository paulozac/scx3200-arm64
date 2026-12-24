package main

import (
	"encoding/binary"
	"errors"
)

// setGUI changes a console PE image into a windowless one, in place.
func setGUI(b []byte) error {
	bad := errors.New("programa com formato inesperado")
	if len(b) < 0x40 || string(b[:2]) != "MZ" {
		return bad
	}
	pe := int(binary.LittleEndian.Uint32(b[0x3c:]))
	const subsystem = 4 + 20 + 68 // signature, file header, offset in the PE32+ optional header
	if pe < 0 || pe+subsystem+2 > len(b) || string(b[pe:pe+4]) != "PE\x00\x00" || binary.LittleEndian.Uint16(b[pe+24:]) != 0x20b {
		return bad
	}
	switch s := b[pe+subsystem:]; binary.LittleEndian.Uint16(s) {
	case 2:
	case 3:
		binary.LittleEndian.PutUint16(s, 2)
	default:
		return bad
	}
	return nil
}
