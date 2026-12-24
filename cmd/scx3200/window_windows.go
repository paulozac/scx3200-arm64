package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"scx3200/internal/lang"
	"scx3200/internal/usb"
)

// The window runs the same commands as the terminal, in a copy of this program
// without a window, and shows what they print.

const windowName = "SCX-3200.exe"

func init() { openWindow = runWindow }

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")

	pRegisterClass   = user32.NewProc("RegisterClassExW")
	pCreateWindow    = user32.NewProc("CreateWindowExW")
	pDefWindowProc   = user32.NewProc("DefWindowProcW")
	pGetMessage      = user32.NewProc("GetMessageW")
	pIsDialogMessage = user32.NewProc("IsDialogMessageW")
	pTranslate       = user32.NewProc("TranslateMessage")
	pDispatch        = user32.NewProc("DispatchMessageW")
	pPostMessage     = user32.NewProc("PostMessageW")
	pSendMessage     = user32.NewProc("SendMessageW")
	pPostQuit        = user32.NewProc("PostQuitMessage")
	pSetWindowText   = user32.NewProc("SetWindowTextW")
	pMoveWindow      = user32.NewProc("MoveWindow")
	pEnableWindow    = user32.NewProc("EnableWindow")
	pSetFocus        = user32.NewProc("SetFocus")
	pShowWindow      = user32.NewProc("ShowWindow")
	pGetClientRect   = user32.NewProc("GetClientRect")
	pLoadCursor      = user32.NewProc("LoadCursorW")
	pGetDpi          = user32.NewProc("GetDpiForWindow")
	pSetDpiContext   = user32.NewProc("SetProcessDpiAwarenessContext")
	pAdjustRect      = user32.NewProc("AdjustWindowRectEx")
	pMessageBox      = user32.NewProc("MessageBoxW")
	pCreateFont      = gdi32.NewProc("CreateFontW")
	pDeleteObject    = gdi32.NewProc("DeleteObject")
	pCreateActCtx    = kernel32.NewProc("CreateActCtxW")
	pActivateActCtx  = kernel32.NewProc("ActivateActCtx")
	pGetSaveName     = comdlg32.NewProc("GetSaveFileNameW")
	pGetOpenName     = comdlg32.NewProc("GetOpenFileNameW")
)

const (
	wmDestroy, wmSize, wmSetFont, wmGetMinMax = 0x0002, 0x0005, 0x0030, 0x0024
	wmCommand, wmDpiChanged, wmApp            = 0x0111, 0x02e0, 0x8000
	wsChild, wsVisible, wsTabstop, wsGroup    = 0x40000000, 0x10000000, 0x00010000, 0x00020000
	wsOverlapped                              = 0x00cf0000
	wsBorder, wsVScroll                       = 0x00800000, 0x00200000
	esReadOnlyText                            = 0x0004 | 0x0800 | 0x0040 // multiline, read only, scrolls by itself
	cbsDropDownList, bsGroupBox               = 0x0003, 0x0007
	cbAddString, cbSetCurSel, cbGetCurSel     = 0x0143, 0x014e, 0x0147
	cbnSelChange                              = 1
	cbResetContent                            = 0x014b
	emSetSel, emScrollCaret                   = 0x00b1, 0x00b7
	margin, outputTop, clientW, clientH       = 12, 262, 640, 560 // at 96 dpi
)

type control struct {
	class      string
	en, pt     string
	style      uintptr
	x, y, w, h int
	click      func()
	items      func() []string
	pick       int
	hwnd       uintptr
}

type window struct {
	hwnd, font uintptr
	dpi        int
	controls   []*control
	output     *control
	status     *control
	dpiBox     *control
	mode       *control
	language   *control
	first      *control

	mu   sync.Mutex
	text string
	busy bool
	done func()
}

var win *window

// recent keeps the last strings handed to Windows out of the garbage
// collector's reach until long after the call that uses them.
var recent struct {
	sync.Mutex
	kept [256]*uint16
	next int
}

func wide(s string) uintptr {
	p, err := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", " "))
	if err != nil {
		return 0
	}
	recent.Lock()
	recent.kept[recent.next%len(recent.kept)] = p
	recent.next++
	recent.Unlock()
	return uintptr(unsafe.Pointer(p))
}

func runWindow() error {
	runtime.LockOSThread()
	if pSetDpiContext.Find() == nil {
		pSetDpiContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	}
	modernControls()
	var inst windows.Handle
	windows.GetModuleHandleEx(0, nil, &inst)
	cursor, _, _ := pLoadCursor.Call(0, 32512)
	class := windows.StringToUTF16Ptr("SCX3200Window")
	wc := struct {
		size, style            uint32
		proc                   uintptr
		extraClass, extraWin   int32
		inst, icon, cursor, bg uintptr
		menu, name             *uint16
		small                  uintptr
	}{proc: windows.NewCallback(windowProc), inst: uintptr(inst), cursor: cursor, bg: 16, name: class} // COLOR_BTNFACE+1
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return err
	}
	win = &window{dpi: 96}
	win.build()
	h, _, err := pCreateWindow.Call(0x00010000, uintptr(unsafe.Pointer(class)), wide("Samsung SCX-3200"), wsOverlapped,
		0x80000000, 0x80000000, clientW, clientH, 0, 0, uintptr(inst), 0) // CW_USEDEFAULT
	if h == 0 {
		return err
	}
	win.hwnd = h
	if pGetDpi.Find() == nil {
		if d, _, _ := pGetDpi.Call(h); d != 0 {
			win.dpi = int(d)
		}
	}
	for i, c := range win.controls {
		c.hwnd, _, _ = pCreateWindow.Call(edge(c), wide(c.class), 0, wsChild|wsVisible|c.style, 0, 0, 10, 10, h, uintptr(100+i), uintptr(inst), 0)
	}
	win.scale()
	win.label()
	w, ht := win.outer(clientW, clientH)
	pMoveWindow.Call(h, uintptr(win.px(80)), uintptr(win.px(60)), uintptr(w), uintptr(ht), 1)
	pShowWindow.Call(h, 1)
	win.say(lang.T("Welcome. On a new computer, use buttons 1, 2 and 3 in that order.", "Olá. Em um computador novo, use os botões 1, 2 e 3 nessa ordem.") + "\n")
	pSetFocus.Call(win.first.hwnd)
	var m struct {
		hwnd    uintptr
		msg     uint32
		wp, lp  uintptr
		time    uint32
		x, y    int32
		private uint32
	}
	for {
		if r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return nil
		}
		if r, _, _ := pIsDialogMessage.Call(h, uintptr(unsafe.Pointer(&m))); r == 0 {
			pTranslate.Call(uintptr(unsafe.Pointer(&m)))
			pDispatch.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}

func edge(c *control) uintptr {
	if c == win.output {
		return 0x00000200 // WS_EX_CLIENTEDGE
	}
	return 0
}

// modernControls asks for the current look of buttons, which programs without
// a manifest do not get. shell32.dll holds a manifest that does it.
func modernControls() {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	c := struct {
		size, flags         uint32
		source              uintptr
		arch, language      uint16
		dir, resource, name uintptr
		module              uintptr
	}{flags: 0x4 | 0x8, source: wide("shell32.dll"), dir: wide(dir), resource: 124} // assembly directory, resource name
	c.size = uint32(unsafe.Sizeof(c))
	if h, _, _ := pCreateActCtx.Call(uintptr(unsafe.Pointer(&c))); h != ^uintptr(0) {
		var cookie uintptr
		pActivateActCtx.Call(h, uintptr(unsafe.Pointer(&cookie)))
	}
}

func (w *window) build() {
	add := func(class, en, pt string, style uintptr, x, y, cw, ch int, click func()) *control {
		c := &control{class: class, en: en, pt: pt, style: style, x: x, y: y, w: cw, h: ch, click: click}
		w.controls = append(w.controls, c)
		return c
	}
	button := func(en, pt string, x, y, cw int, click func()) *control {
		return add("BUTTON", en, pt, wsTabstop, x, y, cw, 30, click)
	}
	group := func(en, pt string, y, ch int) {
		add("BUTTON", en, pt, bsGroupBox|wsGroup, margin, y, clientW-2*margin, ch, nil)
	}
	text := func(en, pt string, x, y, cw int) *control { return add("STATIC", en, pt, 0, x, y, cw, 20, nil) }
	combo := func(x, y, cw, pick int, items func() []string) *control {
		c := add("COMBOBOX", "", "", wsTabstop|wsVScroll|cbsDropDownList, x, y, cw, 220, nil)
		c.items, c.pick = items, pick
		return c
	}

	text("Language", "Idioma", 440, 12, 66)
	first := 0
	if lang.Portuguese() {
		first = 1
	}
	w.language = combo(508, 8, 120, first, func() []string { return []string{"English", "Português"} })
	group("Set up", "Preparar", 34, 64)
	w.first = button("&1. Install the printer", "&1. Instalar a impressora", 24, 56, 190, func() { w.run("install", "instalar") })
	button("&2. Connect the scanner", "&2. Ligar o scanner", 224, 56, 190, w.connectScanner)
	button("&3. Add it to Windows", "&3. Adicionar ao Windows", 424, 56, 192, w.addToWindows)

	group("Use", "Usar", 104, 94)
	text("Mode", "Modo", 24, 126, 44)
	w.mode = combo(70, 122, 144, 0, func() []string {
		return []string{lang.T("Colour", "Colorido"), lang.T("Greyscale", "Tons de cinza"), lang.T("Black and white", "Preto e branco")}
	})
	text("Resolution", "Resolução", 228, 126, 72)
	w.dpiBox = combo(302, 122, 112, 4, func() []string {
		return []string{"75 dpi", "100 dpi", "150 dpi", "200 dpi", "300 dpi", "600 dpi", "1200 dpi"}
	})
	button("&Scan...", "&Digitalizar...", 424, 120, 192, w.scan)
	button("Print an &image...", "Imprimir &imagem...", 24, 158, 190, w.printImage)
	button("&Test page", "Página de &teste", 224, 158, 190, func() { w.run("test", "teste") })
	button("Open the &browser page", "Abrir página no &navegador", 424, 158, 192, func() { w.open("http://127.0.0.1:631/") })

	group("Help", "Ajuda", 204, 0)
	button("Dia&gnose", "Dia&gnóstico", 24, 222, 190, func() { w.run("diagnose", "diagnostico") })
	button("Open the &log", "Abrir o &registro", 224, 222, 190, w.openLog)
	button("&Uninstall...", "Desi&nstalar...", 424, 222, 192, w.uninstall)

	w.output = add("EDIT", "", "", wsTabstop|wsVScroll|esReadOnlyText, margin, outputTop, clientW-2*margin, 0, nil)
	w.status = text("Ready.", "Pronto.", margin, 0, clientW-2*margin)
}

func (w *window) px(v int) int { return v * w.dpi / 96 }

func (w *window) outer(cw, ch int) (int, int) {
	r := windows.Rect{Right: int32(w.px(cw)), Bottom: int32(w.px(ch))}
	pAdjustRect.Call(uintptr(unsafe.Pointer(&r)), wsOverlapped, 0, 0x00010000)
	return int(r.Right - r.Left), int(r.Bottom - r.Top)
}

// scale gives every control its font and place for the current dpi.
func (w *window) scale() {
	old := w.font
	w.font, _, _ = pCreateFont.Call(uintptr(-w.px(14)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, wide("Segoe UI"))
	for _, c := range w.controls {
		pSendMessage.Call(c.hwnd, wmSetFont, w.font, 1)
	}
	if old != 0 {
		pDeleteObject.Call(old)
	}
	w.place()
}

func (w *window) place() {
	var r windows.Rect
	pGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	bottom := int(r.Bottom) - w.px(28)
	for _, c := range w.controls {
		x, y, cw, ch := w.px(c.x), w.px(c.y), w.px(c.w), w.px(c.h)
		switch c {
		case w.output:
			cw, ch = int(r.Right)-2*w.px(margin), max(bottom-y, w.px(40))
		case w.status:
			y, cw = bottom+w.px(5), int(r.Right)-2*w.px(margin)
		}
		if ch == 0 { // the last group has no height of its own
			ch = w.px(outputTop - 8 + 4 - c.y)
		}
		pMoveWindow.Call(c.hwnd, uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), 1)
	}
}

// label writes the texts in the language in use.
func (w *window) label() {
	for _, c := range w.controls {
		if c.items != nil {
			if n, _, _ := pSendMessage.Call(c.hwnd, cbGetCurSel, 0, 0); int32(n) >= 0 {
				c.pick = int(n)
			}
			pSendMessage.Call(c.hwnd, cbResetContent, 0, 0)
			for _, s := range c.items() {
				pSendMessage.Call(c.hwnd, cbAddString, 0, wide(s))
			}
			pSendMessage.Call(c.hwnd, cbSetCurSel, uintptr(c.pick), 0)
		} else if c != w.output {
			pSetWindowText.Call(c.hwnd, wide(lang.T(c.en, c.pt)))
		}
	}
}

func (w *window) chooseLanguage() {
	n, _, _ := pSendMessage.Call(w.language.hwnd, cbGetCurSel, 0, 0)
	if pt := n == 1; pt != lang.Portuguese() {
		lang.Use(pt)
		w.label()
	}
}

func windowProc(h, msg, wp, lp uintptr) uintptr {
	if win.hwnd != 0 && h == win.hwnd {
		switch msg {
		case wmCommand:
			if i := int(wp&0xffff) - 100; lp != 0 && wp>>16 == 0 && i >= 0 && i < len(win.controls) && win.controls[i].click != nil {
				win.controls[i].click()
				return 0
			}
			if lp != 0 && lp == win.language.hwnd && wp>>16 == cbnSelChange {
				win.chooseLanguage()
				return 0
			}
		case wmSize:
			win.place()
		case wmDpiChanged:
			win.dpi = int(wp & 0xffff)
			r := *(**windows.Rect)(unsafe.Pointer(&lp))
			pMoveWindow.Call(h, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 1)
			win.scale()
			return 0
		case wmGetMinMax:
			cw, ch := win.outer(clientW, 420)
			p := *(**[10]int32)(unsafe.Pointer(&lp)) // MINMAXINFO: the fourth point is the smallest size
			p[6], p[7] = int32(cw), int32(ch)
			return 0
		case wmApp:
			win.refresh()
			return 0
		case wmDestroy:
			pPostQuit.Call(0)
			return 0
		}
	}
	r, _, _ := pDefWindowProc.Call(h, msg, wp, lp)
	return r
}

// say adds text to the output; any goroutine may call it.
func (w *window) say(s string) {
	w.mu.Lock()
	for _, r := range s {
		if r == '\r' { // progress rewrites its own line
			w.text = w.text[:strings.LastIndexByte(w.text, '\n')+1]
			continue
		}
		w.text += string(r)
	}
	if len(w.text) > 60000 {
		w.text = strings.ToValidUTF8(w.text[len(w.text)-40000:], "")
	}
	w.mu.Unlock()
	pPostMessage.Call(w.hwnd, wmApp, 0, 0)
}

// refresh runs on the window's own thread.
func (w *window) refresh() {
	w.mu.Lock()
	text, busy, done := strings.ReplaceAll(w.text, "\n", "\r\n"), w.busy, w.done
	w.done = nil
	w.mu.Unlock()
	pSetWindowText.Call(w.output.hwnd, wide(text))
	pSendMessage.Call(w.output.hwnd, emSetSel, uintptr(len(text)), uintptr(len(text)))
	pSendMessage.Call(w.output.hwnd, emScrollCaret, 0, 0)
	for _, c := range w.controls {
		if c.click != nil || c.items != nil {
			pEnableWindow.Call(c.hwnd, map[bool]uintptr{true: 0, false: 1}[busy])
		}
	}
	w.status.en, w.status.pt = "Ready.", "Pronto."
	if busy {
		w.status.en, w.status.pt = "Working...", "Trabalhando..."
	}
	pSetWindowText.Call(w.status.hwnd, wide(lang.T(w.status.en, w.status.pt)))
	if done != nil {
		done()
	}
}

// work runs f away from the window's thread, with the buttons off.
func (w *window) work(f func() error, then func()) {
	w.mu.Lock()
	if w.busy {
		w.mu.Unlock()
		return
	}
	w.busy = true
	w.mu.Unlock()
	w.say("\n")
	go func() {
		err := f()
		w.mu.Lock()
		w.busy = false
		if err == nil {
			w.done = then
		}
		w.mu.Unlock()
		if err != nil {
			w.say(lang.T("It did not work: ", "Não deu certo: ") + err.Error() + "\n")
		} else {
			w.say(lang.T("Done.", "Pronto.") + "\n")
		}
	}()
}

// command runs one of the terminal commands and shows its output.
func (w *window) command(en, pt string, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.Command(self, append([]string{lang.T(en, pt)}, args...)...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	r, pw := io.Pipe()
	c.Stdout, c.Stderr = pw, pw
	read := make(chan struct{})
	go func() {
		defer close(read)
		b, keep := make([]byte, 4096), []byte(nil)
		for {
			n, err := r.Read(b)
			keep = append(keep, b[:n]...)
			// a letter may arrive in two halves
			end := len(keep)
			for i := 1; i <= 3 && i <= len(keep) && err == nil; i++ {
				if x := keep[len(keep)-i]; x >= 0xc0 {
					end = len(keep) - i
					break
				} else if x < 0x80 {
					break
				}
			}
			w.say(string(bytes.ToValidUTF8(keep[:end], []byte("?"))))
			keep = append([]byte(nil), keep[end:]...)
			if err != nil {
				return
			}
		}
	}()
	err = c.Run()
	pw.Close()
	<-read
	if _, failed := err.(*exec.ExitError); failed {
		return lang.Error("see the message above.", "veja a mensagem acima.")
	}
	return err
}

func (w *window) run(en, pt string, args ...string) {
	w.work(func() error { return w.command(en, pt, args...) }, nil)
}

func (w *window) open(what string) {
	if err := windows.ShellExecute(windows.Handle(w.hwnd), nil, windows.StringToUTF16Ptr(what), nil, nil, 1); err != nil {
		w.say(what + ": " + err.Error() + "\n")
	}
}

func (w *window) ask(text string) bool {
	r, _, _ := pMessageBox.Call(w.hwnd, wide(text), wide("Samsung SCX-3200"), 0x4|0x30|0x100) // yes/no, warning, "no" first
	return r == 6
}

func (w *window) uninstall() {
	if w.ask(lang.T("Remove the program and the printer from Windows?", "Remover o programa e a impressora do Windows?")) {
		w.run("uninstall", "desinstalar")
	}
}

func (w *window) openLog() {
	dir, err := appDir()
	if err == nil {
		_, err = os.Stat(filepath.Join(dir, "scx3200.log"))
	}
	if err != nil {
		w.say(lang.T("There is no log yet. It starts when the program is installed.", "Ainda não há registro. Ele começa quando o programa é instalado.") + "\n")
		return
	}
	c := exec.Command("notepad.exe", filepath.Join(dir, "scx3200.log"))
	if err := c.Start(); err != nil {
		w.say(err.Error() + "\n")
	}
}

func (w *window) connectScanner() {
	manual := false
	w.work(func() error {
		list, err := usb.Functions()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return lang.Error("Windows does not see the machine. Check the cable and that it is switched on.",
				"o Windows não vê a máquina. Confira o cabo e se ela está ligada.")
		}
		for _, f := range list {
			if !strings.EqualFold(f.Service, "winusb") {
				continue
			}
			if t, err := usb.OpenScanner(); err == nil {
				t.Close()
				w.say(lang.T("The scanner is connected. Go on to button 3.", "O scanner está ligado. Siga para o botão 3.") + "\n")
				return nil
			}
			return w.command("fix-scanner", "ajustar-scanner")
		}
		manual = true
		w.say(lang.T(`Windows needs you to choose a Microsoft driver for the scanner, once.
In Device Manager, which is opening:

1. Find the SCX-3200 with a warning sign, usually under "Other devices".
2. In Properties > Details > Hardware Ids, check that it ends in MI_00. If it is MI_01, it is the printer: leave it alone.
3. Right-click it: Update driver > Browse my computer for drivers > Let me pick from a list.
4. Choose "Universal Serial Bus devices", then "WinUsb Device", and accept the warning.
5. Come back here and click button 2 again.
`, `O Windows precisa que você escolha um driver da Microsoft para o scanner, uma vez só.
No Gerenciador de Dispositivos, que está abrindo:

1. Ache a SCX-3200 com um aviso, em geral em "Outros dispositivos".
2. Em Propriedades > Detalhes > IDs de Hardware, confira se termina em MI_00. Se for MI_01, é a impressora: não mexa nela.
3. Clique com o botão direito: Atualizar driver > Procurar drivers no meu computador > Permitir que eu escolha em uma lista.
4. Escolha "Dispositivos de barramento serial universal", depois "WinUsb Device", e aceite o aviso.
5. Volte aqui e clique de novo no botão 2.
`))
		return nil
	}, func() {
		if manual {
			w.open("devmgmt.msc")
		}
	})
}

func (w *window) addToWindows() {
	w.say(lang.T(`
In Settings, which is opening, click "Add device", wait for "Samsung SCX-3200 Scanner" and click "Add".
If it is already in the list, there is nothing to do.
`, `
Nas Configurações, que estão abrindo, clique em "Adicionar dispositivo", espere aparecer "Samsung SCX-3200 Scanner" e clique em "Adicionar".
Se ele já estiver na lista, não é preciso fazer nada.
`))
	w.open("ms-settings:printers")
}

func (w *window) scan() {
	mode, _, _ := pSendMessage.Call(w.mode.hwnd, cbGetCurSel, 0, 0)
	res, _, _ := pSendMessage.Call(w.dpiBox.hwnd, cbGetCurSel, 0, 0)
	m := []string{"color", "gray", "lineart"}[min(mode, 2)]
	dpi := []string{"75", "100", "150", "200", "300", "600", "1200"}[min(res, 6)]
	name := lang.T("scan-", "digitalizacao-") + time.Now().Format("20060102-150405")
	file, ok := w.file(pGetSaveName, name, lang.T("PDF|*.pdf|JPEG picture|*.jpg|PNG picture|*.png|", "PDF|*.pdf|Imagem JPEG|*.jpg|Imagem PNG|*.png|"), []string{".pdf", ".jpg", ".png"})
	if !ok {
		return
	}
	w.work(func() error {
		w.say(lang.T("Scanning to ", "Digitalizando para ") + file + "\n")
		return w.command("scan", "digitalizar", "-dpi", dpi, lang.T("-mode", "-modo"), m, file)
	}, func() { w.open(file) })
}

func (w *window) printImage() {
	if file, ok := w.file(pGetOpenName, "", lang.T("Pictures (JPEG, PNG)|*.jpg;*.jpeg;*.png|", "Imagens (JPEG, PNG)|*.jpg;*.jpeg;*.png|"), nil); ok {
		w.run("print", "imprimir", file)
	}
}

// file shows Windows' own dialog to open or save a file.
func (w *window) file(dialog *windows.LazyProc, name, filter string, ext []string) (string, bool) {
	buf := make([]uint16, 4096)
	copy(buf, windows.StringToUTF16(name))
	var f []uint16
	for _, p := range strings.Split(filter, "|") {
		f = append(f, windows.StringToUTF16(p)...)
	}
	o := struct { // OPENFILENAMEW
		size                  uint32
		owner, inst, filter   uintptr
		custom                uintptr
		maxCustom, index      uint32
		file                  *uint16
		maxFile               uint32
		title                 uintptr
		maxTitle              uint32
		dir, caption          uintptr
		flags                 uint32
		fileOffset, extOffset uint16
		defExt                uintptr
		data, hook, template  uintptr
		reserved              uintptr
		reserved2, flagsEx    uint32
	}{owner: w.hwnd, filter: uintptr(unsafe.Pointer(&f[0])), index: 1, file: &buf[0], maxFile: uint32(len(buf)),
		flags: 0x00080000 | 0x2 | 0x4 | 0x8 | 0x800} // explorer, ask before replacing, no read-only box, keep folder, folder must exist
	o.size = uint32(unsafe.Sizeof(o))
	if dialog == pGetOpenName {
		o.flags |= 0x1000 // the file must exist
	}
	r, _, _ := dialog.Call(uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(f)
	if r == 0 {
		return "", false
	}
	path := windows.UTF16ToString(buf)
	if len(ext) > 0 {
		want := ext[min(max(int(o.index)-1, 0), len(ext)-1)]
		known := false
		for _, e := range append(ext, ".jpeg") {
			known = known || strings.EqualFold(filepath.Ext(path), e)
		}
		if !known {
			path += want
			if _, err := os.Stat(path); err == nil && !w.ask(fmt.Sprintf(lang.T("Replace %s?", "Substituir %s?"), path)) {
				return "", false
			}
		}
	}
	return path, true
}
