package krewire

import (
	"io"

	"pkg.krewire.com/go/app/tui"
	"pkg.krewire.com/go/tui/core/prompt"
	"pkg.krewire.com/go/tui/term"
)

// Terminal returns a terminal capability detector for stdout.
func (a *Application) Terminal() *term.Terminal {
	return tui.Terminal()
}

// Prompt returns a Krewire TUI prompt.IO wired to the provided reader/writer.
func (a *Application) Prompt(in io.Reader, out io.Writer) *prompt.IO {
	return tui.Prompt(in, out)
}

// Banner prints a concise Krewire TUI startup banner for the application.
func (a *Application) Banner(out io.Writer, subtitle string) {
	tui.Banner(out, a.cfg.Name, a.cfg.Environment, a.cfg.Addr, subtitle)
}
