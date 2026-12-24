# Samsung SCX-3200 driver for Windows 11 on ARM64

[Leia em português](LEIAME.md)

Print and scan with a Samsung SCX-3200 connected by USB to a Windows 11 ARM64 computer (Snapdragon laptops and similar). Samsung's old drivers were made for Intel and AMD computers and do not install there.

This is an independent project. It is not made or endorsed by Samsung, HP or Microsoft.

**[Download SCX3200-ARM64.zip](../../raw/main/download/SCX3200-ARM64.zip)** (version 0.3.1)

## What it does

**Printing**

- The SCX-3200 becomes a normal Windows printer, for any program that can print.
- 600 dpi black and white, with greys made of dots.
- Paper: A4, Letter, Legal, Oficio, Folio, Executive, B5 (JIS), A5, A6, and No. 10, DL, C5, C6 and Monarch envelopes.
- Several copies, main tray or manual feed, and cancelling a job.
- Out of paper and "printer not found" are reported to Windows.
- A job sent while the machine is off waits until it is back.
- A test page with a frame, a ruler, 16 greys and thin lines.
- JPEG, PNG and PWG raster files can be printed from the command line.

**Scanning**

- The SCX-3200 Scanner becomes a Windows device, for programs that use Windows' own scanning, such as Paint.
- Colour, greyscale, or black and white.
- 75, 100, 150, 200, 300, 600 or 1200 dpi.
- The whole glass or a part of it.
- PDF, JPEG or PNG.
- A small page in the browser, at http://127.0.0.1:631/, scans without any other program. It is in English and Portuguese.
- It can also be reached over eSCL by programs such as NAPS2 (not tested), and from the command line.

**One window for everything**

- Buttons to install, scan, print a picture or the test page, see what is wrong, and remove the program. The language, English or Portuguese, is chosen from a list.
- The same functions exist as commands for the terminal.

**Privacy**

- Nothing leaves the computer: there is no account, no cloud and no telemetry.
- Only this computer can use the printer and the scanner. The scanner's name may be visible to other devices on the network.

**What it does not do**

- Two-sided printing by itself, because the machine cannot.
- Toner level.
- TWAIN: programs that use only TWAIN may not see the scanner.
- Sharing the printer or the scanner with other computers.
- Other models. It looks only for USB device `04E8:3441`.

## Install

You need Windows 11 on ARM64 and the machine connected by USB and switched on. No Windows protection has to be turned off.

The program has no digital signature, so SmartScreen may warn you. If Smart App Control is on, it will probably block the program. In that case, please stop there instead of turning it off.

### 1. The printer

1. Download the zip, right-click it and choose **Extract all**.
2. Double-click **SCX-3200** and press **1. Install the printer**.
3. Accept when Windows asks for administrator permission. It asks up to twice: for a firewall rule that keeps other devices away from the scanner, and to add the printer.

The printer now shows in Windows as **Samsung SCX-3200 Series**, and the Start menu has **SCX-3200**, which opens the same window.

### 2. The scanner

Windows has no driver for the scanner part, so you choose Microsoft's WinUSB for it by hand, once. Press **2. Connect the scanner**: it opens Device Manager and shows these steps.

1. In **Device Manager**, find the SCX-3200 entry with a warning sign, usually under **Other devices**.
2. Open **Properties > Details > Hardware Ids** and check that it shows `VID_04E8&PID_3441&MI_00`. If it shows `MI_01`, it is the printer: leave it alone.
3. Right-click it and choose **Update driver > Browse my computer for drivers > Let me pick from a list**.
4. Choose **Universal Serial Bus devices** (not *controllers*), then **WinUsb Device**, and accept the warning.
5. Press **2. Connect the scanner** again and accept the administrator request.
6. Press **3. Add it to Windows**. In the Settings page that opens, click **Add device**, wait for **Samsung SCX-3200 Scanner** and click **Add**.

Moving the USB cable to another port may mean doing steps 1 to 5 again.

## If something goes wrong

- **Nothing prints or scans, often after a restart:** switch the machine off, wait 10 seconds and switch it on again. See the known problem below.
- **To see what is wrong:** press **Diagnose**. It should show `Printer: OK` and `Scanner: OK`.
- **If Windows refuses the printer:** in **Printers & scanners > Add device > Add manually**, choose the option for an IP address or host name, type IPP, and the address `http://127.0.0.1:631/ipp/print`.
- **If the scanner is not listed under Add device:** open a terminal in the **terminal** folder and run `.\scx3200.exe install -scanner own`, which announces it in another way.
- **The log:** press **Open the log**. It holds the names of printed documents, so read it before you share it.

To remove everything, press **Uninstall**. Remove the scanner in Settings too, and uninstall **WinUsb Device** in Device Manager if you want the scanner part as it was.

### Known problem: the machine can hang after a restart

It happened once, with version 0.1.3: after the laptop restarted, the machine stopped answering over USB, for printing and scanning, until it was switched off and on. The cause is not confirmed. Since version 0.1.4 the program avoids one request that hangs a related model, does not ask for the printer's state while it is working, and tries to reset a machine that does not answer. Whether that cures it has not been confirmed.

## What was tested

On one Windows 11 ARM64 laptop with one SCX-3200, in December 2026:

| Part | Version | Result |
|---|---|---|
| Test page over USB | 0.1.0 | Printed correctly |
| Scan in colour at 150 dpi | 0.1.1 | Correct |
| Windows accepting the printer | 0.1.2 | Added, with the Microsoft IPP Class Driver |
| Scanner as a Windows device | 0.1.3 | Added, with Windows' own eSCL driver |
| Everyday use | 0.1.3 or 0.1.4 | The owner reports that it works well |
| Window with buttons | 0.3.0 | The owner reports that it works |

Without the machine:

| Part | How | Result |
|---|---|---|
| Printer data | Compared with SpliX for 14 paper sizes | The same, byte for byte |
| IPP printer | CUPS ipptool, and a PDF printed through driverless CUPS | IPP/1.1 test without failures. The IPP Everywhere test does not pass in full |
| Scanner protocol | SANE and this program against the same simulated scanner | Same images, in colour at 75 dpi |
| Window | Wine on Linux: every text, the diagnosis, and a scan with the simulated scanner | Works. Installing was not tried there |
| Network scanner | Found and used by sane-airscan on Linux, with the simulated scanner | Works |

**Not tested on the real machine:** version 0.3.1 itself, which only turns the language button of 0.3.0 into a list; a restart with 0.1.4 or later; a job waiting for the machine to be switched on; the reset of a hung machine; the uninstaller; scanning at other resolutions and in grey or black and white; paper other than A4; envelopes; NAPS2.

## Commands

Open a terminal in the **terminal** folder. Each command has a Portuguese twin, and the name you use sets the language of the output.

| English | Portuguese | What it does |
|---|---|---|
| `install` | `instalar` | Installs the program and the printer, and announces the scanner |
| `uninstall` | `desinstalar` | Undoes that |
| `diagnose` | `diagnostico` | Shows what Windows sees of the machine |
| `fix-scanner` | `ajustar-scanner` | Adds a registry value that WinUSB needs |
| `test` | `teste` | Prints the test page |
| `print [-paper A4] FILE` | `imprimir [-papel A4] ARQ` | Prints a JPEG, PNG or PWG raster file |
| `scan [-dpi 300] [-mode color\|gray\|lineart] FILE` | `digitalizar [-dpi 300] [-modo ...] ARQ` | Scans to a .pdf, .jpg or .png file |
| `serve` | `servir` | Runs the printer, the scanner and the page |
| `check FILE.prn` | `conferir ARQ.prn` | Reads back a file made with `test -to DIR` |

Example: `.\scx3200.exe scan -dpi 150 page.pdf`

## How it works

```
Windows programs
  | Microsoft IPP Class Driver
  v
scx3200, 127.0.0.1:631 -> 600 dpi, 1 bit -> QPDL -> usbprint.sys -> printer

Windows scanning
  | Microsoft eSCL driver, which finds the scanner over mDNS
  v
scx3200, port 8632 -> Samsung scanner protocol -> winusb.sys -> scanner
```

It is one program in Go, in a version with a window and one for the terminal, that runs in your user account and starts when you sign in. It installs no kernel driver: `usbprint.sys` and `winusb.sys` come with Windows. Port 631 listens on this computer only. Port 8632 also listens on the network address, because Windows reaches an announced scanner that way, but the firewall rule and the program itself refuse other devices.

## Build

With Go 1.26 or newer: `./build.sh` makes the two programs in `dist/`, `./package.sh` makes the zip, and `go test ./...` runs the tests.

## Licence and credits

GPL version 2, see [LICENSE](LICENSE). The code is derived from:

- **[SpliX](https://github.com/OpenPrinting/splix)**, (C) 2006-2008 Aurélien Croc and contributors, GPL v2: the QPDL printer language and its compression.
- **[SANE](https://gitlab.com/sane-project/backends)**, xerox_mfp backend, (C) 2008-2016 ABC, (C) 2010 Alexander Kuznetsov, GPL v2 or later with the SANE exception: the scanner protocol.

[AirSane](https://github.com/SimulPiscator/AirSane) showed what Windows expects from a network scanner; none of its code is used. `golang.org/x/sys` and `golang.org/x/net` have a BSD licence.

Samsung and SCX are trademarks of their owners, used here only to say which machine this is for.
