//go:build !windows

package lang

import "os"

func system() string { return os.Getenv("LANG") }
