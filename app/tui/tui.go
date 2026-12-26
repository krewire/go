// Package tui is a backward-compatible alias shim over pkg.krewire.com/go/app/term.
//
// Deprecated: Import pkg.krewire.com/go/app/term directly for new code.
// Standalone terminal/CLI/screen primitives live in pkg.krewire.com/go/tui.
package tui

import (
	appterm "pkg.krewire.com/go/app/term"
)

// Functions re-exported from pkg.krewire.com/go/app/term.
var (
	Terminal = appterm.Terminal
	Prompt   = appterm.Prompt
	Banner   = appterm.Banner
	NewCLI   = appterm.NewCLI
	RunCLI   = appterm.RunCLI
)
