// Package web puts the IPP printer, the eSCL scanner and a small page behind
// one HTTP server that only this computer can reach.
package web

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"scx3200/internal/escl"
	"scx3200/internal/ipp"
	"scx3200/internal/scan"
)

//go:embed index.html
var indexHTML string
var index = template.Must(template.New("i").Parse(indexHTML))

// Server wires everything together.
type Server struct {
	Printer  *ipp.Printer
	Scanner  *escl.Source
	Status   func() []string // printer state reasons
	TestPage func() error
}

func local(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

// Handler refuses requests that a web page elsewhere could have caused.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/ipp/print", s.Printer)
	mux.Handle("/ipp/print/", s.Printer)
	mux.Handle("/eSCL/", s.Scanner)
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /icon.png", icon)
	mux.HandleFunc("POST /scan", s.scan)
	mux.HandleFunc("POST /test", func(w http.ResponseWriter, r *http.Request) {
		if err := s.TestPage(); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, "/?lang="+pick(r), http.StatusSeeOther)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := local(r.Host)
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			ok = ok && err == nil && u.Host == r.Host
		}
		if !ok {
			http.Error(w, "this computer only", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// pick chooses the language of the page: the link on it, or what the browser prefers.
func pick(r *http.Request) string {
	l := r.FormValue("lang")
	if l == "" {
		l = r.Header.Get("Accept-Language")
	}
	if strings.HasPrefix(strings.ToLower(l), "pt") {
		return "pt"
	}
	return "en"
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	l := pick(r)
	t := text[l]
	d := struct {
		Lang             string
		T                map[string]string
		Printer, Scanner string
		Jobs             []ipp.JobInfo
	}{l, t, t["printer-ready"], "", s.Printer.Recent(8)}
	for i := range d.Jobs {
		d.Jobs[i].State = t[d.Jobs[i].State]
	}
	for _, x := range s.Status() {
		if d.Printer = t[x]; d.Printer == "" {
			d.Printer = t["attention"]
		}
	}
	if i, err := s.Scanner.Info(); err != nil {
		d.Scanner = err.Error()
	} else {
		d.Scanner = t["ready"] + " (" + i.Vendor + " " + i.Model + ")"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	index.Execute(w, d)
}

func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	dpi, _ := strconv.Atoi(r.FormValue("dpi"))
	mode, ok := map[string]scan.Mode{"color": scan.Color, "gray": scan.Gray, "lineart": scan.Lineart}[r.FormValue("mode")]
	if !ok {
		http.Error(w, "unknown mode", http.StatusBadRequest)
		return
	}
	img, err := s.Scanner.Scan(r.Context(), scan.Params{DPI: dpi, Mode: mode})
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	f := r.FormValue("format")
	b, err := img.Encode(f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", map[string]string{"pdf": "application/pdf", "png": "image/png", "jpeg": "image/jpeg"}[f])
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="scan-%s.%s"`, time.Now().Format("20060102-150405"), strings.Replace(f, "jpeg", "jpg", 1)))
	w.Write(b)
}

var iconPNG = func() []byte {
	m := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	box := func(x0, y0, x1, y1 int, c color.NRGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				m.SetNRGBA(x, y, c)
			}
		}
	}
	dark, light := color.NRGBA{50, 60, 75, 255}, color.NRGBA{235, 238, 242, 255}
	box(34, 14, 94, 50, light)
	box(14, 46, 114, 96, dark)
	box(34, 80, 94, 116, light)
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}()

func icon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Write(iconPNG)
}
