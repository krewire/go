// Package tui is the Layer 4 terminal UI helper adapter inside
// pkg.krewire.com/go/app, delegating terminal detection and CLI kernels to
// pkg.krewire.com/go/app/term and the standalone Layer 5 pkg.krewire.com/go/tui
// library.
package tui

import (
	"io"

	appterm "pkg.krewire.com/go/app/term"
	"pkg.krewire.com/go/tui/core/prompt"
	"pkg.krewire.com/go/tui/term"
)

// Terminal detects terminal capabilities for stdout.
func Terminal() *term.Terminal {
	return appterm.NewKernel(appterm.Options{}).Terminal
}

// Prompt constructs a Krewire TUI prompt.IO wired to in and out.
func Prompt(in io.Reader, out io.Writer) *prompt.IO {
	k := appterm.NewKernel(appterm.Options{In: in, Out: out})
	return &prompt.IO{
		In:   k.In,
		Out:  k.Out,
		Term: k.Terminal,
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
