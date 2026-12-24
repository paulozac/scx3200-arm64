// Package usb reaches the two halves of the SCX-3200 on Windows:
//
//   - the printer interface, through Microsoft's own usbprint.sys, which Windows
//     binds to every USB printer by class;
//   - the scanner interface, through Microsoft's own WinUSB (winusb.sys), which
//     has to be picked once in Device Manager.
//
// No kernel driver of ours is involved.
package usb

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"scx3200/internal/lang"
)

// USB identity: Samsung SCX-3200 series (from SANE's xerox_mfp.conf).
const (
	VID = 0x04e8
	PID = 0x3441
)

var idPrefix = fmt.Sprintf("vid_%04x&pid_%04x", VID, PID)

func isOurs(path string) bool { return strings.Contains(strings.ToLower(path), idPrefix) }

// ErrNoPrinter and ErrNoScanner mean that the interface was not found.
var (
	ErrNoPrinter = lang.Error("printer not found: check the USB cable and that it is switched on", "impressora não encontrada: confira o cabo USB e se ela está ligada")
	ErrHung      = lang.Error("the machine does not answer; switch it off and on again", "a multifuncional não responde; desligue e ligue de novo")
	ErrNoScanner = lang.Error("scanner not found: WinUSB still has to be chosen for it in Device Manager (see the README)", "scanner não encontrado: falta ligar o WinUSB a ele no Gerenciador de Dispositivos (veja o LEIAME)")
)

// Function is one node of the device as Windows sees it.
type Function struct {
	Instance, Name, Service, Class string
	Compatible                     []string
	Problem                        uint32
}

// FilePort writes jobs to files; it stands in for the printer in tests.
type FilePort struct{ Dir string }

func (f FilePort) create() (io.WriteCloser, error) {
	return os.Create(filepath.Join(f.Dir, time.Now().Format("20060102-150405.000")+".prn"))
}

// Open implements ipp.Port.
func (f FilePort) Open(context.Context) (io.WriteCloser, error) { return f.create() }

// Reasons implements ipp.Port.
func (FilePort) Reasons() []string { return nil }
