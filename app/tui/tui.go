// Package tui composes pkg.krewire.com/go/tui/core/prompt and pkg.krewire.com/go/tui/term
// into the Krewire Framework TUI runtime.
package tui

import (
	"io"
	"os"

	"pkg.krewire.com/go/tui/core/prompt"
	"pkg.krewire.com/go/tui/term"
)

// Terminal detects terminal capabilities for stdout.
func Terminal() *term.Terminal {
	return term.NewTerminalFor(os.Stdout)
}

// Prompt constructs a Krewire TUI prompt.IO wired to in and out.
func Prompt(in io.Reader, out io.Writer) *prompt.IO {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	return &prompt.IO{
		In:   in,
		Out:  out,
		Term: term.NewTerminalFor(os.Stdout),
	}
}

// Banner prints a formatted startup banner using Krewire TUI.
func Banner(out io.Writer, name, env, addr, subtitle string) {
	p := Prompt(nil, out)
	p.Intro(name)
	if subtitle != "" {
		p.Note(subtitle, env+" · "+addr)
	}
}
