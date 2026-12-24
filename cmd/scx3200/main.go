// Command scx3200 lets Windows 11 on ARM64 print to and scan from a Samsung
// SCX-3200 without any kernel driver of its own. See README.md
// (English) or LEIAME.md (Portuguese).
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"scx3200/internal/escl"
	"scx3200/internal/fakescan"
	"scx3200/internal/ipp"
	"scx3200/internal/lang"
	"scx3200/internal/qpdl"
	"scx3200/internal/raster"
	"scx3200/internal/scan"
	"scx3200/internal/usb"
	"scx3200/internal/web"
)

var version = "dev"

// windowed tells the program with a window from the one for the terminal; they
// are the same file but for a mark in its header.
var windowed = func() bool { return false }

var openWindow = func() error { return nil }

// commands is completed by install_windows.go.
var commands = map[string]func([]string) error{
	"diagnose": diagnose, "test": testPage, "print": printFile, "scan": scanFile, "serve": serve, "check": check,
}

// portuguese maps the Portuguese command names, which came first, to the English ones.
var portuguese = map[string]string{
	"diagnostico": "diagnose", "teste": "test", "imprimir": "print", "digitalizar": "scan", "servir": "serve",
	"conferir": "check", "instalar": "install", "desinstalar": "uninstall", "ajustar-scanner": "fix-scanner",
}

// text and number define a flag under its English and its Portuguese name.
func text(fs *flag.FlagSet, en, pt, value, help string) *string {
	p := fs.String(lang.T(en, pt), value, help)
	if en != pt {
		fs.StringVar(p, lang.T(pt, en), value, lang.T("same as -"+en, "o mesmo que -"+pt))
	}
	return p
}

func number(fs *flag.FlagSet, en, pt string, value int, help string) *int {
	p := fs.Int(lang.T(en, pt), value, help)
	fs.IntVar(p, lang.T(pt, en), value, lang.T("same as -"+en, "o mesmo que -"+pt))
	return p
}

const usageEN = `scx3200 %s (%s/%s)

  scx3200 install                    installs the program and the printer in Windows
  scx3200 uninstall                  undoes the installation
  scx3200 fix-scanner                only if diagnose does not find the scanner with WinUSB
  scx3200 diagnose                   shows what Windows sees of the machine
  scx3200 test [-to DIR]             prints the test page
  scx3200 print [-paper A4] FILE     prints a JPEG, PNG or PWG raster
  scx3200 scan [-dpi 300] [-mode color|gray|lineart] FILE.pdf|jpg|png
  scx3200 serve [-port 631]          runs the IPP printer, the eSCL scanner and the page
  scx3200 check FILE.prn             reads back a file made with -to

Os mesmos comandos em português: scx3200 ajuda
`

const usagePT = `scx3200 %s (%s/%s)

  scx3200 instalar                  instala o programa e a impressora no Windows
  scx3200 desinstalar               desfaz a instalação
  scx3200 ajustar-scanner           só se o diagnóstico não achar o scanner com o WinUSB
  scx3200 diagnostico               mostra o que o Windows vê da máquina
  scx3200 teste [-para DIR]         imprime a página de teste
  scx3200 imprimir [-papel A4] ARQ  imprime um JPEG, PNG ou PWG raster
  scx3200 digitalizar [-dpi 300] [-modo color|gray|lineart] ARQ.pdf|jpg|png
  scx3200 servir [-porta 631]       liga a impressora IPP, o scanner eSCL e a página
  scx3200 conferir ARQ.prn          lê de volta um arquivo gerado com -para

The same commands in English: scx3200 help
`

func main() {
	usage := func(code int) {
		fmt.Printf(lang.T(usageEN, usagePT), version, runtime.GOOS, runtime.GOARCH)
		os.Exit(code)
	}
	if len(os.Args) < 2 {
		if windowed() {
			if err := openWindow(); err != nil {
				os.Exit(1)
			}
			return
		}
		usage(2)
	}
	// The name of the command sets the language of everything it prints.
	name := os.Args[1]
	if name == "ajuda" || name == "help" {
		lang.Use(name == "ajuda")
		usage(0)
	}
	f := commands[name]
	if en, ok := portuguese[name]; ok {
		lang.Use(true)
		f = commands[en]
	} else if f != nil {
		lang.Use(false)
	}
	if f == nil {
		usage(2)
	}
	if err := f(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, lang.T("Error:", "Erro:"), err)
		os.Exit(1)
	}
}

func interruptible() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

// port returns the real printer, or a folder when dir is set.
func port(dir string) ipp.Port {
	if dir != "" {
		return usb.FilePort{Dir: dir}
	}
	return usb.Printer{}
}

func send(p ipp.Port, title string, pages func(func(*qpdl.Bitmap) error) error) error {
	ctx, stop := interruptible()
	defer stop()
	out, err := p.Open(ctx)
	if err != nil {
		return err
	}
	w := qpdl.NewWriter(out, qpdl.Job{User: "scx3200", Title: title})
	err = pages(w.Page)
	return errors.Join(err, w.Close(), out.Close())
}

func testPage(args []string) error {
	fs := flag.NewFlagSet("test", flag.ExitOnError)
	dir := text(fs, "to", "para", "", lang.T("write to DIR instead of printing", "grava em DIR em vez de imprimir"))
	fs.Parse(args)
	err := send(port(*dir), lang.T("test page", "pagina de teste"), func(page func(*qpdl.Bitmap) error) error {
		return page(raster.TestPage(qpdl.Medias[0]))
	})
	if err == nil {
		fmt.Println(lang.T("Sent. The page has a frame, an arrow pointing up, a ruler in centimetres, shades of grey and thin lines.",
			"Enviado. A página tem moldura, seta para cima, régua em centímetros, tons de cinza e linhas finas."))
	}
	return err
}

func printFile(args []string) error {
	fs := flag.NewFlagSet("print", flag.ExitOnError)
	dir := text(fs, "to", "para", "", lang.T("write to DIR instead of printing", "grava em DIR em vez de imprimir"))
	paper := text(fs, "paper", "papel", "A4", lang.T("paper size", "tamanho do papel"))
	fs.Parse(args)
	m, ok := qpdl.ByName(*paper)
	if !ok {
		return fmt.Errorf(lang.T("unknown paper %q", "papel %q desconhecido"), *paper)
	}
	if fs.NArg() != 1 {
		return lang.Error("say which file to print", "diga qual arquivo imprimir")
	}
	b, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	return send(port(*dir), filepath.Base(fs.Arg(0)), func(page func(*qpdl.Bitmap) error) error {
		if bytes.HasPrefix(b, []byte("RaS2")) {
			return raster.ReadPWG(bytes.NewReader(b), m, page)
		}
		p, err := raster.ReadImage(bytes.NewReader(b), m)
		if err != nil {
			return err
		}
		return page(p)
	})
}

func scanFile(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	dpi := fs.Int("dpi", 300, lang.T("resolution", "resolução"))
	mode := text(fs, "mode", "modo", "color", "color, gray, lineart")
	fake := text(fs, "simulator", "simulador", os.Getenv("SCX3200_SIMULATOR"), lang.T("TCP address of a simulated scanner", "endereço TCP de um scanner simulado"))
	fs.Parse(args)
	m, ok := map[string]scan.Mode{"color": scan.Color, "gray": scan.Gray, "lineart": scan.Lineart}[*mode]
	if !ok || fs.NArg() != 1 {
		return lang.Error("usage: scan [-dpi N] [-mode color|gray|lineart] file.pdf|jpg|png", "uso: digitalizar [-dpi N] [-modo color|gray|lineart] arquivo.pdf|jpg|png")
	}
	format := map[string]string{".pdf": "pdf", ".jpg": "jpeg", ".jpeg": "jpeg", ".png": "png"}[strings.ToLower(filepath.Ext(fs.Arg(0)))]
	if format == "" {
		return lang.Error("the file name must end in .pdf, .jpg or .png", "o arquivo precisa terminar em .pdf, .jpg ou .png")
	}
	t, err := scannerOpener(*fake)()
	if err != nil {
		return err
	}
	defer t.Close()
	s, err := scan.Open(t)
	if err != nil {
		return err
	}
	fmt.Printf(lang.T("%s %s, resolutions %v, glass %.1f x %.1f cm\n", "%s %s, resoluções %v, vidro %.1f x %.1f cm\n"), s.Info.Vendor, s.Info.Model, s.Info.DPIs,
		float64(s.Info.MaxW)*2.54/1200, float64(s.Info.MaxH)*2.54/1200)
	ctx, stop := interruptible()
	defer stop()
	img, err := s.Scan(ctx, scan.Params{DPI: *dpi, Mode: m}, func(f float64) { fmt.Printf("\r%3.0f%%", f*100) })
	fmt.Println()
	if err != nil {
		return err
	}
	b, err := img.Encode(format)
	if err != nil {
		return err
	}
	fmt.Printf("%d x %d pixels\n", img.W, img.H)
	return os.WriteFile(fs.Arg(0), b, 0o644)
}

// scannerOpener reaches the USB scanner, or a simulator over TCP in tests.
func scannerOpener(addr string) func() (scan.Transport, error) {
	if addr == "" {
		return usb.OpenScanner
	}
	return func() (scan.Transport, error) {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			return nil, err
		}
		return fakescan.Conn{Conn: c}, nil
	}
}

// afterDiagnose adds what only Windows can tell.
var afterDiagnose = func() {}

func diagnose([]string) error {
	defer afterDiagnose()
	fmt.Printf(lang.T("scx3200 %s, program %s/%s\n\n", "scx3200 %s, programa %s/%s\n\n"), version, runtime.GOOS, runtime.GOARCH)
	list, err := usb.Functions()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Printf(lang.T("Windows sees no USB device %04X:%04X. Check the cable and the power.\n", "O Windows não vê nenhum aparelho USB %04X:%04X. Confira o cabo e a energia.\n"), usb.VID, usb.PID)
	}
	winusb := false
	for _, f := range list {
		winusb = winusb || strings.EqualFold(f.Service, "winusb")
		fmt.Printf(lang.T("%s\n  name %q, service %q, class %q, problem %d\n  %s\n", "%s\n  nome %q, serviço %q, classe %q, problema %d\n  %s\n"), f.Instance, f.Name, f.Service, f.Class, f.Problem, strings.Join(f.Compatible, " "))
	}
	fmt.Println()
	id, err := (usb.Printer{}).DeviceID()
	if err != nil && !errors.Is(err, usb.ErrNoPrinter) {
		fmt.Println(lang.T("Printer: no answer:", "Impressora: sem resposta:"), err)
		fmt.Println(lang.T("  trying to reset it...", "  tentando destravar..."))
		if err := (usb.Printer{}).SoftReset(); err != nil {
			fmt.Println(" ", err)
		}
		time.Sleep(2 * time.Second)
		id, err = (usb.Printer{}).DeviceID()
	}
	if err != nil {
		fmt.Println(lang.T("Printer: NO:", "Impressora: NÃO:"), err)
	} else {
		fmt.Println(lang.T("Printer: OK:", "Impressora: OK:"), id)
		if r := (usb.Printer{}).Reasons(); len(r) > 0 {
			fmt.Println(lang.T("  state:", "  estado:"), strings.Join(r, ", "))
		}
	}
	t, err := usb.OpenScanner()
	if err != nil {
		if winusb && errors.Is(err, usb.ErrNoScanner) {
			err = lang.Error("WinUSB is right, but a registry value is missing. Run: scx3200 fix-scanner", "o WinUSB está certo, falta um registro. Rode: scx3200 ajustar-scanner")
		}
		fmt.Println(lang.T("Scanner: NO:", "Scanner: NÃO:"), err)
		return nil
	}
	defer t.Close()
	s, err := scan.Open(t)
	if err != nil {
		fmt.Println(lang.T("Scanner: open, but it did not answer as expected:", "Scanner: aberto, mas não respondeu como esperado:"), err)
		return nil
	}
	fmt.Printf("Scanner: OK: %+v\n", s.Info)
	return nil
}

func check(args []string) error {
	if len(args) != 1 {
		return lang.Error("say which file to check", "diga qual arquivo conferir")
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	_, pages, err := qpdl.Decode(b)
	for i, p := range pages {
		out := fmt.Sprintf("%s-%d.pbm", args[0], i+1)
		os.WriteFile(out, append(fmt.Appendf(nil, "P4\n%d %d\n", p.W, p.H), p.Pix...), 0o644)
		fmt.Printf(lang.T("page %d: paper %d, %d copies, %d bands, %dx%d -> %s\n", "página %d: papel %d, %d cópia(s), %d faixas, %dx%d -> %s\n"), i+1, p.Code, p.Copies, p.Bands, p.W, p.H, out)
	}
	return err
}

func machineUUID(part string) string {
	host, _ := os.Hostname()
	h := sha256.Sum256([]byte("scx3200:" + part + host))
	h[6], h[8] = h[6]&0x0f|0x80, h[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	portNr := number(fs, "port", "porta", 631, lang.T("TCP port, this computer only", "porta TCP, só neste computador"))
	logFile := fs.String("log", "", lang.T("write the log to this file", "grava o registro neste arquivo"))
	dir := text(fs, "to", "para", "", lang.T("write jobs to DIR instead of printing", "grava os trabalhos em DIR em vez de imprimir"))
	fake := text(fs, "simulator", "simulador", os.Getenv("SCX3200_SIMULATOR"), lang.T("TCP address of a simulated scanner", "endereço TCP de um scanner simulado"))
	device := fs.String("scanner", "", lang.T("announce the scanner to Windows: auto, windows or own", "anuncia o scanner para o Windows: auto, windows ou proprio"))
	fs.Parse(args)

	var out io.Writer = os.Stderr
	if *logFile != "" {
		if st, err := os.Stat(*logFile); err == nil && st.Size() > 5<<20 {
			os.Rename(*logFile, *logFile+".old")
		}
		f, err := os.OpenFile(*logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	l := log.New(out, "", log.LstdFlags)
	tmp, err := os.MkdirTemp("", "scx3200-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	uuid := machineUUID("")
	p := port(*dir)
	src := &escl.Source{Open: scannerOpener(*fake), UUID: machineUUID("scanner:"), Log: l}
	h := (&web.Server{
		Printer: ipp.New(p, "urn:uuid:"+uuid, tmp, l), Scanner: src, Status: p.Reasons,
		TestPage: func() error {
			return send(p, lang.T("test page", "pagina de teste"), func(page func(*qpdl.Bitmap) error) error {
				return page(raster.TestPage(qpdl.Medias[0]))
			})
		},
	}).Handler()

	srv := &http.Server{Handler: h, ReadHeaderTimeout: 15 * time.Second, ErrorLog: l}
	errs := make(chan error, 2)
	listening := false
	for _, a := range []string{"127.0.0.1", "::1"} { // "localhost" may mean either
		ln, err := net.Listen("tcp", net.JoinHostPort(a, fmt.Sprint(*portNr)))
		if err != nil {
			if a == "127.0.0.1" {
				l.Print(err)
				return fmt.Errorf(lang.T("port %d is in use: %w", "a porta %d está ocupada: %w"), *portNr, err)
			}
			continue
		}
		listening = true
		go func() { errs <- srv.Serve(ln) }()
	}
	if listening {
		l.Printf("scx3200 %s: http://127.0.0.1:%d/ and /ipp/print", version, *portNr)
	}
	ctx, stop := interruptible()
	defer stop()
	if *device != "" {
		told := make(chan struct{})
		defer func() { stop(); <-told }()
		go func() { defer close(told); offerScanner(ctx, *device, src, l) }()
	}
	select {
	case <-ctx.Done():
		return srv.Close()
	case err := <-errs:
		return err
	}
}
