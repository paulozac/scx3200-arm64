package ipp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"scx3200/internal/qpdl"
)

type fakePort struct {
	mu  sync.Mutex
	on  bool
	buf bytes.Buffer
}

func (f *fakePort) Open(context.Context) (io.WriteCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return nil, errors.New("off")
	}
	return f, nil
}
func (f *fakePort) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.buf.Write(b)
}
func (f *fakePort) Close() error      { return nil }
func (f *fakePort) Reasons() []string { return nil }

func request(op uint16, attrs ...Attr) *Message {
	return &Message{Major: 2, Code: op, ID: 1, Groups: []Group{{Tag: tagOperation, Attrs: append([]Attr{
		{"attributes-charset", str(tagCharset, "utf-8")},
		{"attributes-natural-language", str(tagLanguage, "en")},
		uri("printer-uri", "ipp://localhost/ipp/print"),
	}, attrs...)}}}
}

func call(t *testing.T, url string, m *Message, doc []byte) *Message {
	t.Helper()
	r, err := http.Post(url, "application/ipp", bytes.NewReader(append(m.Encode(), doc...)))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	out, err := Decode(bufio.NewReader(r.Body))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCodec(t *testing.T) {
	m := request(opPrintJob, resolution("r", 300, 600), boolean("b", true), intRange("i", 1, 9),
		collection("c", []Attr{collection("s", []Attr{integer("x", 1), integer("y", 2, 3)}), keyword("k", "a", "b")}, []Attr{integer("z", 4)}))
	r := bufio.NewReader(bytes.NewReader(append(m.Encode(), "DOC"...)))
	got, err := Decode(r)
	if err != nil {
		t.Fatal(err)
	}
	if rest, _ := io.ReadAll(r); string(rest) != "DOC" {
		t.Errorf("document data is %q", rest)
	}
	if !bytes.Equal(got.Encode(), m.Encode()) || !reflect.DeepEqual(got.Groups[0].Attrs[0], m.Groups[0].Attrs[0]) {
		t.Error("round trip differs")
	}
	raw := m.Encode()
	for n := 0; n < len(raw); n++ { // truncated messages must fail, not panic
		if _, err := Decode(bufio.NewReader(bytes.NewReader(raw[:n]))); err == nil {
			t.Fatalf("accepted %d of %d bytes", n, len(raw))
		}
	}
}

func TestWaitsForPrinterAndCancels(t *testing.T) {
	port := &fakePort{}
	p := New(port, "urn:uuid:00000000-0000-8000-8000-000000000000", t.TempDir(), log.New(io.Discard, "", 0))
	p.retry = 5 * time.Millisecond
	srv := httptest.NewServer(p)
	defer srv.Close()
	img := image.NewGray(image.Rect(0, 0, 30, 40)) // black
	var doc bytes.Buffer
	png.Encode(&doc, img)

	state := func(id int) int {
		r := call(t, srv.URL, request(opGetJobAttrs, integer("job-id", id)), nil)
		return attrInt(find(r.group(tagJob), "job-state"))
	}
	until := func(id, want int) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
			if state(id) == want {
				return
			}
		}
		t.Fatalf("job %d is in state %d, want %d", id, state(id), want)
	}
	for id := 1; id <= 2; id++ {
		if r := call(t, srv.URL, request(opPrintJob, name("job-name", "x")), doc.Bytes()); r.Code != stOK {
			t.Fatalf("print-job: %#x", r.Code)
		}
	}
	until(1, jobStopped) // printer is off: the job waits
	if r := call(t, srv.URL, request(opCancelJob, integer("job-id", 1)), nil); r.Code != stOK {
		t.Fatalf("cancel: %#x", r.Code)
	}
	until(1, jobCanceled)
	until(2, jobStopped)
	port.mu.Lock()
	port.on = true
	port.mu.Unlock()
	until(2, jobDone)
	port.mu.Lock()
	defer port.mu.Unlock()
	if _, pages, err := qpdl.Decode(port.buf.Bytes()); err != nil || len(pages) != 1 {
		t.Errorf("%d pages, %v", len(pages), err)
	}
}

func TestRefuses(t *testing.T) {
	p := New(&fakePort{on: true}, "urn:uuid:00000000-0000-8000-8000-000000000000", t.TempDir(), log.New(io.Discard, "", 0))
	srv := httptest.NewServer(p)
	defer srv.Close()
	for i, c := range []struct {
		m    *Message
		doc  string
		want uint16
	}{
		{request(opPrintJob, mime("document-format", "application/pdf")), "%PDF", stBadFormat},
		{request(opPrintJob), "", stBadRequest},
		{request(0x4001), "", stNoSuchOp},
		{request(opCancelJob, integer("job-id", 99)), "", stNotFound},
		{&Message{Major: 9, Code: opGetPrinter, ID: 1}, "", stVersion},
	} {
		if r := call(t, srv.URL, c.m, []byte(c.doc)); r.Code != c.want {
			t.Errorf("case %d: %#x, want %#x", i, r.Code, c.want)
		}
	}
}
