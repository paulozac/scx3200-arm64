package escl

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOwnMachine(t *testing.T) {
	h := OwnMachine([]string{"localhost", "PC"}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		from, host, origin string
		code               int
	}{
		{"192.0.2.5:40000", "192.0.2.5:8632", "", 200},
		{"192.0.2.5:40000", "pc.local:8632", "", 200},
		{"127.0.0.1:40000", "localhost:8632", "", 200},
		{"192.0.2.9:40000", "192.0.2.5:8632", "", 403}, // another device
		{"192.0.2.5:40000", "evil.example", "", 403},
		{"192.0.2.5:40000", "192.0.2.5:8632", "http://evil.example", 403},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr, r.Host = c.from, c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.0.2.5"), Port: 8632}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.code {
			t.Errorf("%+v: %d", c, w.Code)
		}
	}
}
