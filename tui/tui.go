// Package tui provides a unified entry point for Krewire terminal UI:
// ANSI styling/terminal detection and CLI environment/JSON result helpers.
package tui

import (
	tcore "pkg.krewire.com/go/tui/core"
	"pkg.krewire.com/go/tui/term"
)

// Terminal & styling.
type (
	Color    = term.Color
	Style    = term.Style
	Terminal = term.Terminal
)

var (
	Paint       = term.Paint
	RawPaint    = term.RawPaint
	Sanitize    = term.Sanitize
	IsTerminal  = term.IsTerminal
	NewTerminal = term.NewTerminal
)

// CLI environment, output modes, & structured output.
type (
	Env        = tcore.Env
	Result     = tcore.Result
	OutputMode = tcore.OutputMode
)

const (
	ModeColored = tcore.ModeColored
	ModePlain   = tcore.ModePlain
	ModeUI      = tcore.ModeUI
	ModeJSON    = tcore.ModeJSON
	ModeAgent   = tcore.ModeAgent
	ModeCompact = tcore.ModeCompact
)

var (
	NewEnv              = tcore.NewEnv
	RenderJSON          = tcore.RenderJSON
	WriteJSON           = tcore.WriteJSON
	ResultOK            = tcore.ResultOK
	ResultErr           = tcore.ResultErr
	Suggest             = tcore.Suggest
	RegisterOutputFlags = tcore.RegisterOutputFlags
	ResolveOutputMode   = tcore.ResolveOutputMode
	SetActiveOutputMode = tcore.SetActiveOutputMode
	ActiveOutputMode    = tcore.ActiveOutputMode
)
