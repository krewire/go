package tui_test

import (
	"flag"
	"testing"

	fwtui "pkg.krewire.com/go/app/tui"
	"pkg.krewire.com/go/core/errors"
	tuicore "pkg.krewire.com/go/tui/core"
)

func TestNewCLIAndRunCLI(t *testing.T) {
	ran := false
	cliApp := fwtui.NewCLI("demo-cli", "0.1.0", "Demo CLI capability")
	cliApp.Command(tuicore.NewCommand("ping", "ping test", nil, func(_ *flag.FlagSet) errs.ExitCode {
		ran = true
		return errs.ExitCodeSuccess
	}))
	code := fwtui.RunCLI(cliApp, []string{"ping"})
	if code != 0 || !ran {
		t.Fatalf("RunCLI = (code=%d, ran=%v), want (0, true)", code, ran)
	}
}
