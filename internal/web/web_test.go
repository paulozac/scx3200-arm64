package web

import (
	"io"
	"log"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"scx3200/internal/escl"
	"scx3200/internal/fakescan"
	"scx3200/internal/ipp"
	"scx3200/internal/scan"
	"scx3200/internal/usb"
)

func TestOnlyThisComputer(t *testing.T) {
	l := log.New(io.Discard, "", 0)
	port := usb.FilePort{Dir: t.TempDir()}
	h := (&Server{
		Printer: ipp.New(port, "urn:uuid:00000000-0000-8000-8000-000000000000", t.TempDir(), l),
		Scanner: &escl.Source{Log: l, UUID: "u", Open: func() (scan.Transport, error) {
			a, b := net.Pipe()
			go (&fakescan.Device{Planar: true}).Serve(b)
			return fakescan.Conn{Conn: a}, nil
		}},
		Status: port.Reasons, TestPage: func() error { return nil },
	}).Handler()
	try := func(method, host, origin, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const scanForm = "dpi=75&mode=color&format=pdf"
	for _, c := range []struct {
		method, host, origin, path, body string
		want                             int
	}{
		{"GET", "127.0.0.1:631", "", "/", "", 200},
		{"GET", "localhost:631", "", "/?lang=pt", "", 200},
		{"GET", "localhost:631", "", "/eSCL/ScannerCapabilities", "", 200},
		{"GET", "[::1]:631", "", "/icon.png", "", 200},
		{"POST", "localhost:631", "http://localhost:631", "/scan", scanForm, 200},
		{"POST", "localhost:631", "https://evil.example", "/scan", scanForm, 403},
		{"POST", "localhost:631", "null", "/test", "", 403},
		{"GET", "evil.example:631", "", "/", "", 403}, // DNS rebinding
		{"POST", "localhost:631", "", "/scan", "dpi=77&mode=color&format=pdf", 503},
	} {
		if w := try(c.method, c.host, c.origin, c.path, c.body); w.Code != c.want {
			t.Errorf("%+v: %d %s", c, w.Code, w.Body.String()[:min(80, w.Body.Len())])
		}
	}
}

func TestTexts(t *testing.T) {
	for k := range text["en"] {
		if text["pt"][k] == "" {
			t.Error("missing in Portuguese:", k)
		}
	}
	if len(text["en"]) != len(text["pt"]) {
		t.Error("the languages differ in size")
	}
}
