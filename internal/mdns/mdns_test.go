package mdns

import (
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestResponse(t *testing.T) {
	s := Service{Instance: "Samsung SCX-3200 Scanner", Type: "_uscan._tcp", Host: "h", Port: 8632, Text: [][2]string{{"rs", "eSCL"}}}
	b, err := s.response([4]byte{192, 0, 2, 1}, false)
	if err != nil {
		t.Fatal(err)
	}
	var m dnsmessage.Message
	if err := m.Unpack(b); err != nil {
		t.Fatal(err)
	}
	if n := len(m.Answers); n != 5 {
		t.Fatal(n)
	}
	if v := m.Answers[2].Body.(*dnsmessage.SRVResource); v.Port != 8632 || v.Target.String() != "h.local." {
		t.Fatal(v)
	}
	if s.asks(b) {
		t.Fatal("answered a response")
	}
	for n, want := range map[string]bool{"_uscan._tcp.local.": true, "_USCAN._tcp.local.": true, "_ipp._tcp.local.": false} {
		q := dnsmessage.Message{Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(n), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}}}
		b, _ := q.Pack()
		if s.asks(b) != want {
			t.Error(n)
		}
	}
}
