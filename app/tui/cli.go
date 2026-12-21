package tui

import (
	tui "pkg.krewire.com/go/tui/core"
)

// NewCLI constructs a composable Krewire TUI CLI application.
func NewCLI(name, version, summary string) *tui.App {
	app := tui.NewApp(name, version)
	if summary != "" {
		app.WithDescription(summary)
	}
	return app
}

// RunCLI executes a Krewire TUI CLI application with args and returns its exit code.
func RunCLI(cliApp *tui.App, args []string) int {
	if cliApp == nil {
		return 1
	}
	return int(cliApp.Run(args))
}
