package app

import (
	"io"

	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/tui/term"
	appterm "pkg.krewire.com/go/app/term"
)

// Terminal returns a terminal capability detector for stdout.
func (a *Application) Terminal() *term.Terminal {
	return appterm.Terminal()
}

// Prompt returns a Krewire TUI prompt.IO wired to the provided reader/writer.
func (a *Application) Prompt(in io.Reader, out io.Writer) *prompt.IO {
	return appterm.Prompt(in, out)
}

// Banner prints a concise Krewire TUI startup banner for the application.
func (a *Application) Banner(out io.Writer, subtitle string) {
	appterm.Banner(out, a.cfg.Name, a.cfg.Environment, a.cfg.Addr, subtitle)
}
