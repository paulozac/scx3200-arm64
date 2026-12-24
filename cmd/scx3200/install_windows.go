package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"scx3200/internal/lang"
	"scx3200/internal/mdns"
	"scx3200/internal/usb"
)

const (
	background   = "scx3200-fundo.exe"
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue     = "SCX3200"
	ruleName     = "SCX3200-Scanner"
	shortcutName = "SCX-3200.lnk"
	printURL     = "http://127.0.0.1:631/ipp/print"
	// same value as guidOwn in internal/usb
	scannerGUID = "{7d1c3f52-3b0e-4c58-9a41-5cf8320004e8}"
)

func init() {
	commands["install"] = install
	commands["uninstall"] = uninstall
	commands["fix-scanner"] = fixScanner
	afterDiagnose = systemView
	windowed = func() bool {
		var h windows.Handle
		if windows.GetModuleHandleEx(0, nil, &h) != nil {
			return false
		}
		base := *(*unsafe.Pointer)(unsafe.Pointer(&h))
		pe := *(*int32)(unsafe.Add(base, 0x3c))
		return *(*uint16)(unsafe.Add(base, int(pe)+4+20+68)) == windowSubsystem
	}
}

func appDir() (string, error) {
	d := os.Getenv("LOCALAPPDATA")
	if d == "" {
		return "", errors.New("LOCALAPPDATA is not set")
	}
	return filepath.Join(d, "SCX3200"), nil
}

// place writes a copy of this program for the terminal or for windows. Windows
// can hold the old file for a while after the program has ended.
func place(from, to string, subsystem uint16) error {
	if strings.EqualFold(from, to) {
		return nil
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := setSubsystem(b, subsystem); err != nil {
		return err
	}
	for i := 0; ; i++ {
		if err = os.WriteFile(to, b, 0o755); err == nil {
			return nil
		}
		if i == 20 {
			return fmt.Errorf(lang.T("the old version is still open, close it and try again: %w", "a versão antiga ainda está aberta, feche e tente de novo: %w"), err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// shortcut puts the window in the Start menu.
func shortcut(target string) error {
	q := func(s string) string { return strings.ReplaceAll(s, "'", "''") }
	_, err := powershell("$s = (New-Object -ComObject WScript.Shell).CreateShortcut([Environment]::GetFolderPath('Programs') + '\\" + shortcutName + "'); $s.TargetPath = '" + q(target) + "'; $s.WorkingDirectory = '" + q(filepath.Dir(target)) + "'; $s.Save()")
	return err
}

func encoded(script string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(script)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func powershell(script string) (string, error) {
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encoded("$ProgressPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8;"+script))
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}

// elevated runs a script as administrator (Windows asks first) and returns what it printed.
func elevated(script string) (string, error) {
	f, err := os.CreateTemp("", "scx3200-*.txt")
	if err != nil {
		return "", err
	}
	f.Close()
	defer os.Remove(f.Name())
	inner := "& { try { " + script + "; 'DONE' } catch { \"ERROR: $_\" } } | Out-File -Encoding utf8 -LiteralPath '" + strings.ReplaceAll(f.Name(), "'", "''") + "'"
	_, err = powershell("Start-Process -Wait -WindowStyle Hidden -Verb RunAs powershell.exe -ArgumentList '-NoProfile','-NonInteractive','-EncodedCommand','" + encoded(inner) + "'")
	if err != nil {
		return "", fmt.Errorf(lang.T("the administrator step did not run: %w", "a etapa de administrador não rodou: %w"), err)
	}
	b, _ := os.ReadFile(f.Name())
	s := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
	if m, bad := strings.CutPrefix(s, "ERROR: "); bad {
		return "", errors.New(m)
	}
	s, done := strings.CutSuffix(s, "DONE")
	if !done {
		return "", fmt.Errorf(lang.T("the administrator step stopped halfway (output: %q)", "a etapa de administrador parou no meio (saída: %q)"), s)
	}
	return strings.TrimSpace(s), nil
}

func stopBackground() {
	c := exec.Command("taskkill.exe", "/f", "/im", background)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	c.Run()
	time.Sleep(500 * time.Millisecond)
}

func install(args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	how := fs.String("scanner", "auto", lang.T("how to announce the scanner: auto, windows, own or no", "como anunciar o scanner: auto, windows, proprio ou nao"))
	fs.Parse(args)
	switch *how {
	case "nao":
		*how = "no"
	case "auto", "windows", "own", "proprio", "no":
	default:
		return lang.Error("-scanner takes auto, windows, own or no", "-scanner aceita auto, windows, proprio ou nao")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		return lang.Error("run this in a normal terminal, not as administrator; Windows asks for permission when it is needed",
			"rode em um terminal comum, não como administrador; o Windows pede a permissão na hora certa")
	}
	dir, err := appDir()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	stopBackground()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, subsystem := range map[string]uint16{"scx3200.exe": consoleSubsystem, windowName: windowSubsystem, background: windowSubsystem} {
		if err := place(self, filepath.Join(dir, name), subsystem); err != nil {
			return err
		}
	}
	if err := shortcut(filepath.Join(dir, windowName)); err != nil {
		fmt.Println(lang.T("The Start menu shortcut was not made:", "O atalho no menu Iniciar não foi criado:"), err)
	}
	bg, logFile := filepath.Join(dir, background), filepath.Join(dir, "scx3200.log")
	cmd := []string{lang.T("serve", "servir"), "-log", logFile}
	if *how != "no" {
		// The scanner listens on the network address too, because Windows
		// reaches it that way. The rule keeps every other device out, and it
		// comes first so that Windows shows no firewall question.
		if have, _ := powershell("(Get-NetFirewallRule -Name '" + ruleName + "' -ErrorAction SilentlyContinue).Name"); have == "" {
			fmt.Println(lang.T("Windows will ask for administrator permission to add a firewall rule that keeps other devices away from the scanner.",
				"O Windows vai pedir permissão de administrador para criar uma regra de firewall que impede outros aparelhos de usar o scanner."))
			if _, err := elevated("if (-not (Get-NetFirewallRule -Name '" + ruleName + "' -ErrorAction SilentlyContinue)) { New-NetFirewallRule -Name '" + ruleName + "' -DisplayName 'SCX-3200: " + lang.T("scanner for this computer only", "scanner só neste computador") + "' -Direction Inbound -Action Block -Protocol TCP -Profile Any -Program '" + strings.ReplaceAll(bg, "'", "''") + "' -ErrorAction Stop | Out-Null }"); err != nil {
				return fmt.Errorf(lang.T("the firewall rule was not added: %w", "a regra de firewall não foi criada: %w"), err)
			}
		}
		cmd = append(cmd, "-scanner", *how)
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	err = k.SetStringValue(runValue, windows.ComposeCommandLine(append([]string{bg}, cmd...)))
	k.Close()
	if err != nil {
		return err
	}
	if err := exec.Command(bg, cmd...).Start(); err != nil {
		return err
	}
	up := false
	for i := 0; i < 40 && !up; i++ {
		time.Sleep(250 * time.Millisecond)
		if r, err := http.Get("http://127.0.0.1:631/icon.png"); err == nil {
			up = r.StatusCode == 200
			r.Body.Close()
		}
	}
	if !up {
		return fmt.Errorf(lang.T("the background program did not answer; see %s", "o programa de fundo não respondeu; veja %s"), logFile)
	}
	fmt.Printf(lang.T("1/3 Program installed in %s and running. It starts by itself when you sign in to Windows.\n",
		"1/3 Programa instalado em %s e ligado. Ele volta sozinho quando você entra no Windows.\n"), dir)

	find := `Get-Printer | Where-Object { $_.Name -like '*SCX-3200*' -and $_.DriverName -like 'Microsoft IPP*' } | ForEach-Object { $_.Name + ' | ' + $_.DriverName + ' | ' + $_.PortName }`
	if have, _ := powershell(find); have != "" {
		fmt.Println(lang.T("2/3 The printer was already in Windows:", "2/3 A impressora já estava no Windows:"), have)
	} else {
		fmt.Println(lang.T("2/3 Adding the printer. Windows will ask for administrator permission.",
			"2/3 Adicionando a impressora. O Windows vai pedir permissão de administrador."))
		if _, err := elevated("Add-Printer -IppURL '" + printURL + "' -ErrorAction Stop"); err != nil {
			return fmt.Errorf(lang.T("Windows did not add the printer: %w\nSee \"If Windows refuses the printer\" in the README",
				"o Windows não adicionou a impressora: %w\nVeja \"Se o Windows recusar a impressora\" no LEIAME"), err)
		}
		have, _ := powershell(find)
		if have == "" {
			have = lang.T("its name was not found; look in Settings > Bluetooth & devices > Printers & scanners",
				"não achei o nome dela; confira em Configurações > Bluetooth e dispositivos > Impressoras e scanners")
		}
		fmt.Println(lang.T("    Printer:", "    Impressora:"), have)
	}
	if *how == "no" {
		return nil
	}
	fmt.Println(lang.T("3/3 Announcing the scanner to Windows...", "3/3 Anunciando o scanner para o Windows..."))
	s, ok := scannerService(machineUUID("scanner:"), shortHost()), false
	for i := 0; i < 5 && !ok; i++ {
		ok, err = mdns.Visible(context.Background(), s, 6*time.Second)
	}
	if !ok {
		if err != nil {
			fmt.Println("    ", err)
		}
		return fmt.Errorf(lang.T("the scanner did not show up; see %s", "o scanner não apareceu; veja %s"), logFile)
	}
	fmt.Printf(lang.T(`    Windows sees the scanner. If it is not there yet, add it:
    Settings > Bluetooth & devices > Printers & scanners > Add device
    and click Add next to %q.
`, `    O Windows está vendo o scanner. Se ele ainda não foi adicionado:
    Configurações > Bluetooth e dispositivos > Impressoras e scanners > Adicionar dispositivo
    e clique em Adicionar ao lado de %q.
`), s.Instance)
	return nil
}

func uninstall([]string) error {
	dir, err := appDir()
	if err != nil {
		return err
	}
	stopBackground()
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		k.DeleteValue(runValue)
		k.Close()
	}
	_, err = elevated(`Get-Printer | Where-Object { $_.Name -like '*SCX-3200*' -and $_.DriverName -like 'Microsoft IPP*' } | Remove-Printer -ErrorAction Stop; Remove-NetFirewallRule -Name '` + ruleName + `' -ErrorAction SilentlyContinue`)
	powershell("Remove-Item -ErrorAction SilentlyContinue -LiteralPath ([Environment]::GetFolderPath('Programs') + '\\" + shortcutName + "')")
	for _, f := range []string{"scx3200.exe", windowName, background, "scx3200.log", "scx3200.log.old"} {
		os.Remove(filepath.Join(dir, f)) // the running copy stays; harmless
	}
	os.Remove(dir)
	if err == nil {
		fmt.Println(lang.T("Removed. If you added the scanner in Settings, remove it there too. To put the scanner back as it was, uninstall \"WinUsb Device\" in Device Manager.",
			"Removido. Se você adicionou o scanner nas Configurações, remova por lá também. Para devolver o scanner ao estado original, desinstale o \"WinUsb Device\" no Gerenciador de Dispositivos."))
	}
	return err
}

// fixScanner gives the scanner a device interface when WinUSB alone made none.
func fixScanner([]string) error {
	out, err := elevated(`$d = Get-PnpDevice -PresentOnly | Where-Object { $_.InstanceId -like 'USB\VID_04E8&PID_3441*' -and $_.Service -eq 'WINUSB' };
if (-not $d) { throw '` + lang.T("no part of the SCX-3200 is using WinUSB", "nenhuma parte da SCX-3200 está usando o WinUSB") + `' }
foreach ($x in $d) {
  $k = 'HKLM:\SYSTEM\CurrentControlSet\Enum\' + $x.InstanceId + '\Device Parameters';
  if (-not (Get-ItemProperty -LiteralPath $k -Name DeviceInterfaceGUIDs -ErrorAction SilentlyContinue)) {
    New-ItemProperty -LiteralPath $k -Name DeviceInterfaceGUIDs -PropertyType MultiString -Value '` + scannerGUID + `' -ErrorAction Stop | Out-Null }
  & pnputil.exe /restart-device $x.InstanceId | Out-Null;
  $x.InstanceId }`)
	if err != nil {
		return err
	}
	fmt.Println(lang.T("Fixed:", "Ajustado:"), out)
	for i := 0; i < 20; i++ { // Windows needs a moment to restart the device
		time.Sleep(500 * time.Millisecond)
		if t, err := usb.OpenScanner(); err == nil {
			t.Close()
			fmt.Println(lang.T("The scanner opened. Run: scx3200 diagnose", "O scanner abriu. Rode: scx3200 diagnostico"))
			return nil
		}
	}
	fmt.Println(lang.T("It still does not open. Switch the machine off and on again and run: scx3200 diagnose",
		"Ainda não abriu. Desligue a multifuncional, ligue de novo e rode: scx3200 diagnostico"))
	return nil
}

// systemView says how Windows sees the scanner; it ends the diagnostic.
func systemView() {
	s := scannerService("", shortHost())
	ok, err := mdns.Visible(context.Background(), s, 6*time.Second)
	fmt.Println(lang.T("Scanner announced on this computer:", "Scanner anunciado neste computador:"), map[bool]string{true: lang.T("yes", "sim"), false: lang.T("no", "não")}[ok])
	if err != nil {
		fmt.Println("   ", err)
	}
	out, _ := powershell(`Get-PnpDevice -Class Image,WSDScanDevice -ErrorAction SilentlyContinue | ForEach-Object { '    ' + $_.Status + ' | ' + $_.FriendlyName + ' | ' + $_.InstanceId }; Get-ChildItem "$env:windir\INF" -Filter '*escl*.inf' | ForEach-Object { '    ` + lang.T("Windows driver: ", "driver do Windows: ") + `' + $_.Name }`)
	fmt.Println(lang.T("Scanners in Windows:", "Scanners no Windows:"))
	if out == "" {
		out = lang.T("none", "nenhum")
	}
	fmt.Println("   ", out)
}
