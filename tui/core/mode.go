package tui

import (
	"flag"
	"sync"
)

// OutputMode selects how CLI commands render output across stdout/stderr.
type OutputMode string

const (
	// ModeText is the default styled colored ASCII/Unicode terminal output mode.
	ModeText OutputMode = "text"
	// ModeUI enables full-screen interactive GUI-in-terminal UI mode.
	ModeUI OutputMode = "ui"
	// ModeJSON emits deterministic machine-readable JSON on stdout.
	ModeJSON OutputMode = "json"
	// ModeAgent emits compact, token-efficient structured output for AI agents.
	ModeAgent OutputMode = "agent"
)

var (
	modeMu     sync.RWMutex
	activeMode = ModeText
)

// SetActiveOutputMode records the active output mode for the current command invocation.
func SetActiveOutputMode(m OutputMode) {
	modeMu.Lock()
	defer modeMu.Unlock()
	if m == "" {
		m = ModeText
	}
	activeMode = m
}

// ActiveOutputMode returns the currently active output mode (defaults to ModeText).
func ActiveOutputMode() OutputMode {
	modeMu.RLock()
	defer modeMu.RUnlock()
	if activeMode == "" {
		return ModeText
	}
	return activeMode
}

// RegisterOutputFlags registers the universal --text, --ui, --json, and --agent
// flags on fs without failing if a command already registered one of them.
func RegisterOutputFlags(fs *flag.FlagSet) {
	if fs.Lookup("text") == nil {
		fs.Bool("text", false, "plain human-readable text output (default)")
	}
	if fs.Lookup("ui") == nil {
		fs.Bool("ui", false, "rich TrueColor / interactive terminal UI output")
	}
	if fs.Lookup("json") == nil {
		fs.Bool("json", false, "machine-readable JSON output")
	}
	if fs.Lookup("agent") == nil {
		fs.Bool("agent", false, "compact deterministic output for AI agents")
	}
}

// ResolveOutputMode determines the effective OutputMode from explicit flags.
// Precedence when multiple flags are passed: json > agent > ui > text.
// Defaults to ModeText when none are explicitly set.
func ResolveOutputMode(fs *flag.FlagSet) OutputMode {
	if fs == nil {
		return ModeText
	}
	if isBoolFlagSet(fs, "json") {
		return ModeJSON
	}
	if isBoolFlagSet(fs, "agent") {
		return ModeAgent
	}
	if isBoolFlagSet(fs, "ui") {
		return ModeUI
	}
	if isBoolFlagSet(fs, "text") {
		return ModeText
	}
	return ModeText
}

func isBoolFlagSet(fs *flag.FlagSet, name string) bool {
	if f := fs.Lookup(name); f != nil {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			return f.Value.String() == "true"
		}
	}
	return false
}
