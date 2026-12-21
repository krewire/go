package showcase

import (
	"flag"
	"fmt"
	"io"
	"os"

	"pkg.krewire.com/go/tui/core"
	"pkg.krewire.com/go/tui/core/prompt"
	"pkg.krewire.com/go/tui/term"
)

// BuildApp constructs the Krewire TUI showcase application model.
func BuildApp(out io.Writer) *tui.App {
	app := tui.NewApp("krew", "0.1.0")
	t := term.NewTerminalFor(os.Stdout)
	if f, ok := out.(*os.File); ok {
		t = term.NewTerminalFor(f)
	} else {
		t = term.NewTerminalFor(nil)
	}
	p := &prompt.IO{Out: out, Term: t}
	app.Command(tui.NewCommand(
		"info",
		"Print terminal capabilities",
		nil,
		func(_ *flag.FlagSet) tui.ExitCode {
			fmt.Fprintf(out, "%s color=%v\n", t.Paint("krewire-tui", term.ColorGreen, []term.Style{term.StyleBold}), t.ColorSupported)
			return tui.ExitCodeSuccess
		},
	))
	app.Command(tui.NewCommand(
		"demo",
		"Render interactive prompt components",
		nil,
		func(_ *flag.FlagSet) tui.ExitCode {
			p.Intro("Krewire TUI")
			p.Note("Zero-dependency polyglot TUI HUD components.", "Prompt Suite")
			p.Divider("Telemetry")
			p.StatusBadge("pkg.krewire.com/go/tui", "HUD-READY")
			p.Table([]string{"Component", "Runtime"}, [][]string{
				{"pkg.krewire.com/go/tui/core/prompt", "Go"},
				{"@krewire/tui", "TypeScript"},
			})
			p.Progress("Ready", 10, 10, 20)
			p.Outro("All components active.")
			return tui.ExitCodeSuccess
		},
	))
	return app
}
