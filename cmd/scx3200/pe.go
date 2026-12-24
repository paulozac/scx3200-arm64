package main

import (
	"encoding/binary"
	"errors"
)

// Subsystems in the PE header: they decide whether a program gets a console.
const (
	windowSubsystem  = 2
	consoleSubsystem = 3
)

// setSubsystem turns a console PE image into a windowed one or back, in place.
func setSubsystem(b []byte, to uint16) error {
	bad := errors.New("unexpected program format")
	if len(b) < 0x40 || string(b[:2]) != "MZ" {
		return bad
	}
	pe := int(binary.LittleEndian.Uint32(b[0x3c:]))
	const subsystem = 4 + 20 + 68 // signature, file header, offset in the PE32+ optional header
	if pe < 0 || pe+subsystem+2 > len(b) || string(b[pe:pe+4]) != "PE\x00\x00" || binary.LittleEndian.Uint16(b[pe+24:]) != 0x20b {
		return bad
	}
	s := b[pe+subsystem:]
	if now := binary.LittleEndian.Uint16(s); now != windowSubsystem && now != consoleSubsystem {
		return bad
	}
	binary.LittleEndian.PutUint16(s, to)
	return nil
}
