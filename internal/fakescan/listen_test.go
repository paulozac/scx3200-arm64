package fakescan

import (
	"net"
	"os"
	"testing"
	"time"
)

// TestListen keeps a simulator on FAKESCAN_ADDR so other programs (SANE) can use it.
func TestListen(t *testing.T) {
	a := os.Getenv("FAKESCAN_ADDR")
	if a == "" {
		t.Skip("FAKESCAN_ADDR not set")
	}
	l, err := net.Listen("tcp", a)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(10*time.Minute, func() { l.Close() })
	(&Device{Planar: true, Busy: 2}).Listen(l)
}
