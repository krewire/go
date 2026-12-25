package tui

import (
	"flag"
	"sync"
)

// OutputMode selects how CLI commands render output across stdout/stderr.
type OutputMode string

const (
	// ModeColored is the default styled colored ASCII/Unicode terminal output mode.
	ModeColored OutputMode = "colored"
	// ModePlain emits unstyled plain text without ANSI escapes or box borders.
	ModePlain OutputMode = "plain"
	// ModeUI enables full-screen interactive GUI-in-terminal UI mode.
	ModeUI OutputMode = "ui"
	// ModeJSON emits deterministic machine-readable JSON on stdout.
	ModeJSON OutputMode = "json"
	// ModeAgent emits deterministic machine-parseable output designed specifically for AI agents.
	ModeAgent OutputMode = "agent"
	// ModeCompact emits concise, low-noise output readable by both humans and AI context windows.
	ModeCompact OutputMode = "compact"
)

var (
	modeMu     sync.RWMutex
	activeMode = ModeColored
)

// SetActiveOutputMode records the active output mode for the current command invocation.
func SetActiveOutputMode(m OutputMode) {
	modeMu.Lock()
	defer modeMu.Unlock()
	if m == "" {
		m = ModeColored
	}
	activeMode = m
}

// ActiveOutputMode returns the currently active output mode (defaults to ModeColored).
func ActiveOutputMode() OutputMode {
	modeMu.RLock()
	defer modeMu.RUnlock()
	if activeMode == "" {
		return ModeColored
	}
	return activeMode
}

// RegisterOutputFlags registers the universal --colored, --plain, --ui, --json, --agent,
// and --compact flags on fs without failing if a command already registered one of them.
func RegisterOutputFlags(fs *flag.FlagSet) {
	if fs.Lookup("colored") == nil {
		fs.Bool("colored", false, "styled colored ASCII/Unicode output (default)")
	}
	if fs.Lookup("plain") == nil {
		fs.Bool("plain", false, "plain unstyled text output without colors or borders")
	}
	if fs.Lookup("ui") == nil {
		fs.Bool("ui", false, "full-screen interactive terminal UI output")
	}
	if fs.Lookup("json") == nil {
		fs.Bool("json", false, "machine-readable JSON output")
	}
	if fs.Lookup("agent") == nil {
		fs.Bool("agent", false, "compact deterministic output for AI agents")
	}
	if fs.Lookup("compact") == nil {
		fs.Bool("compact", false, "concise low-noise output friendly for both humans and AI")
	}
}

// ResolveOutputMode determines the effective OutputMode from explicit flags.
// Precedence when multiple flags are passed: json > compact > agent > ui > plain > colored.
// Defaults to ModeColored when none are explicitly set.
func ResolveOutputMode(fs *flag.FlagSet) OutputMode {
	if fs == nil {
		return ModeColored
	}
	if isBoolFlagSet(fs, "json") {
		return ModeJSON
	}
	if isBoolFlagSet(fs, "compact") {
		return ModeCompact
	}
	if isBoolFlagSet(fs, "agent") {
		return ModeAgent
	}
	if isBoolFlagSet(fs, "ui") {
		return ModeUI
	}
	if isBoolFlagSet(fs, "plain") {
		return ModePlain
	}
	if isBoolFlagSet(fs, "colored") {
		return ModeColored
	}
	return ModeColored
}

func isBoolFlagSet(fs *flag.FlagSet, name string) bool {
	if f := fs.Lookup(name); f != nil {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			return f.Value.String() == "true"
		}
	}
	return false
}
