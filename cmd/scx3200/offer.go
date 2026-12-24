package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"scx3200/internal/escl"
	"scx3200/internal/mdns"
)

const scannerPort = 8632

func shortHost() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	return h
}

func scannerService(uuid, host string) mdns.Service {
	return mdns.Service{
		Instance: "Samsung SCX-3200 Scanner", Type: "_uscan._tcp", Host: host, Port: scannerPort,
		Text: [][2]string{
			{"txtvers", "1"}, {"vers", "2.0"}, {"pdl", "application/pdf,image/jpeg,image/png"},
			{"ty", "Samsung SCX-3200 Scanner"}, {"note", "USB"}, {"uuid", uuid}, {"rs", "eSCL"},
			{"cs", "binary,grayscale,color"}, {"is", "platen"}, {"duplex", "F"},
		},
	}
}

// offerScanner makes the scanner look like a network one to this computer, so
// that Windows can add it with the eSCL driver it already has.
func offerScanner(ctx context.Context, how string, src *escl.Source, l *log.Logger) {
	ln, err := net.Listen("tcp4", fmt.Sprintf(":%d", scannerPort))
	if err != nil {
		l.Print("scanner as a device: ", err)
		return
	}
	own := "scx3200-" + src.UUID[:8] // must not clash with the name Windows announces
	mux := http.NewServeMux()
	mux.Handle("/eSCL/", src)
	srv := &http.Server{Handler: escl.OwnMachine([]string{"localhost", shortHost(), own}, mux), ReadHeaderTimeout: 15 * time.Second, ErrorLog: l}
	go srv.Serve(ln)
	defer srv.Close()

	s := scannerService(src.UUID, shortHost())
	if how != "proprio" && how != "own" {
		withdraw, err := mdns.Register(s)
		if err != nil {
			l.Print("announcement by Windows: ", err)
		} else {
			ok, err := mdns.Visible(ctx, s, 8*time.Second)
			l.Printf("announcement by Windows: made; seen by this computer: %v %v", ok, err)
			if ok || how == "windows" || ctx.Err() != nil {
				<-ctx.Done()
				withdraw()
				return
			}
			withdraw()
		}
		if how == "windows" {
			return
		}
	}
	s.Host = own
	go func() {
		ok, err := mdns.Visible(ctx, s, 8*time.Second)
		l.Printf("own announcement: made; seen by this computer: %v %v", ok, err)
	}()
	for ctx.Err() == nil { // without a network, try again later
		if err := mdns.Respond(ctx, s, l); err != nil {
			l.Print("own announcement: ", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Minute):
			}
		}
	}
}
