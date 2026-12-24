// Package lang picks between English and Portuguese texts.
package lang

import (
	"strings"
	"sync/atomic"
)

var portuguese atomic.Bool

func init() { portuguese.Store(strings.HasPrefix(strings.ToLower(system()), "pt")) }

// Use sets the language: true for Portuguese, false for English.
func Use(pt bool) { portuguese.Store(pt) }

// Portuguese reports the language in use.
func Portuguese() bool { return portuguese.Load() }

// T returns the text in the language in use.
func T(en, pt string) string {
	if portuguese.Load() {
		return pt
	}
	return en
}

type message struct{ en, pt string }

func (m *message) Error() string { return T(m.en, m.pt) }

// Error makes an error whose text follows the language in use.
func Error(en, pt string) error { return &message{en, pt} }
