package tui

import (
	"flag"
	"testing"

	errs "pkg.krewire.com/go/core/errors"
)

func TestOutputModeFlagsAndDefaultText(t *testing.T) {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	RegisterOutputFlags(fs)
	// Calling twice must be idempotent (no panic).
	RegisterOutputFlags(fs)
	if got := ResolveOutputMode(fs); got != ModeText {
		t.Fatalf("default mode = %q, want %q", got, ModeText)
	}

	for _, tc := range []struct {
		args []string
		want OutputMode
	}{
		{[]string{"--ui"}, ModeUI},
		{[]string{"--plain"}, ModePlain},
		{[]string{"--json"}, ModeJSON},
		{[]string{"--agent"}, ModeAgent},
		{[]string{"--text"}, ModeText},
		{[]string{"--ui", "--json"}, ModeJSON},
		{[]string{"--text", "--plain"}, ModePlain},
		{[]string{"--text", "--agent"}, ModeAgent},
	} {
		sub := flag.NewFlagSet("case", flag.ContinueOnError)
		RegisterOutputFlags(sub)
		if err := sub.Parse(tc.args); err != nil {
			t.Fatalf("Parse(%v): %v", tc.args, err)
		}
		if got := ResolveOutputMode(sub); got != tc.want {
			t.Errorf("args=%v got=%q want=%q", tc.args, got, tc.want)
		}
	}

	var seen OutputMode
	app := NewApp("demo", "0.1.0").Command(NewCommand("ping", "ping", nil, func(_ *flag.FlagSet) errs.ExitCode {
		seen = ActiveOutputMode()
		return errs.ExitCodeSuccess
	}))
	if code := app.Run([]string{"ping", "--agent"}); code != errs.ExitCodeSuccess || seen != ModeAgent {
		t.Fatalf("app.Run(--agent) = (%v, %q), want (0, agent)", code, seen)
	}
	if code := app.Run([]string{"ping"}); code != errs.ExitCodeSuccess || seen != ModeText {
		t.Fatalf("app.Run(default) = (%v, %q), want (0, text)", code, seen)
	}
}
