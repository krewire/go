package tui_test

import (
	"testing"

	"pkg.krewire.com/go/tui"
)

func TestUnifiedTUI(t *testing.T) {
	if tui.NewTerminal() == nil {
		t.Fatal("expected Terminal")
	}
	env := tui.NewEnv("krew")
	if env == nil {
		t.Fatal("expected Env")
	}
	res := tui.ResultOK("done")
	if !res.OK {
		t.Fatal("expected OK result")
	}
}
