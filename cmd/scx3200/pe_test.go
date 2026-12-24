package main

import (
	"bytes"
	"os"
	"testing"
)

// TestSetGUI needs a console build and a -H=windowsgui build of the same source.
func TestSetGUI(t *testing.T) {
	a, b := os.Getenv("PE_CONSOLE"), os.Getenv("PE_GUI")
	if a == "" || b == "" {
		t.Skip("PE_CONSOLE / PE_GUI not set")
	}
	x, _ := os.ReadFile(a)
	want, _ := os.ReadFile(b)
	if err := setGUI(x); err != nil {
		t.Fatal(err)
	}
	n := 0
	for i := range min(len(x), len(want)) {
		if x[i] != want[i] {
			n++
		}
	}
	t.Logf("%d and %d bytes, %d differ", len(x), len(want), n)
	if setGUI(bytes.Repeat([]byte("x"), 500)) == nil {
		t.Error("garbage accepted")
	}
}
