//go:build !windows

package usb

import (
	"context"
	"io"

	"scx3200/internal/lang"
	"scx3200/internal/scan"
)

var errOS = lang.Error("USB works on Windows only", "USB só funciona no Windows")

// Printer is the USB printer port.
type Printer struct{}

func (Printer) Open(context.Context) (io.WriteCloser, error) { return nil, errOS }
func (Printer) Reasons() []string                            { return []string{"offline-report"} }
func (Printer) SoftReset() error                             { return errOS }
func (Printer) DeviceID() (string, error)                    { return "", errOS }

// OpenScanner opens the scanner interface.
func OpenScanner() (scan.Transport, error) { return nil, errOS }

// Functions lists the parts of the device that Windows sees.
func Functions() ([]Function, error) { return nil, errOS }
