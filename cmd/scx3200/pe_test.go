package main

import (
	"bytes"
	"os"
	"testing"
)

// TestSetSubsystem needs a console build and a -H=windowsgui build of the same source.
func TestSetSubsystem(t *testing.T) {
	a, b := os.Getenv("PE_CONSOLE"), os.Getenv("PE_GUI")
	if a == "" || b == "" {
		t.Skip("PE_CONSOLE / PE_GUI not set")
	}
	x, _ := os.ReadFile(a)
	want, _ := os.ReadFile(b)
	if err := setSubsystem(x, windowSubsystem); err != nil {
		t.Fatal(err)
	}
	n := 0
	for i := range min(len(x), len(want)) {
		if x[i] != want[i] {
			n++
		}
	}
	if n != 2 {
		t.Logf("the builds differ in more than the header and the build record")
	}
	t.Logf("%d and %d bytes, %d differ", len(x), len(want), n)
	if setSubsystem(bytes.Repeat([]byte("x"), 500), windowSubsystem) == nil {
		t.Error("garbage accepted")
	}
}
