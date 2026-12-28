package term

import (
	"io"
	"os"

	tcore "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	tueterm "github.com/krewire/ui/tui/term"
)

// Terminal detects terminal capabilities for stdout.
func Terminal() *tueterm.Terminal {
	return tueterm.NewTerminalFor(os.Stdout)
}

// Prompt constructs a Krewire TUI prompt.IO wired to in and out.
func Prompt(in io.Reader, out io.Writer) *prompt.IO {
	k := NewKernel(Options{In: in, Out: out})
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

// NewCLI constructs a composable Krewire TUI CLI application.
func NewCLI(name, version, summary string) *tcore.App {
	app := tcore.NewApp(name, version)
	if summary != "" {
		app.WithDescription(summary)
	}
	return app
}

// RunCLI executes a Krewire TUI CLI application with args and returns its exit code.
func RunCLI(cliApp *tcore.App, args []string) int {
	if cliApp == nil {
		return 1
	}
	return int(cliApp.Run(args))
}
