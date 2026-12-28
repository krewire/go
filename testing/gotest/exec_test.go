package gotest

import (
	"context"
	"testing"
	"time"
)

func TestLocalRunValidationAndExecution(t *testing.T) {
	loc := Local{MaxOutput: 128}

	empty := loc.Run(context.Background(), Command{})
	if empty.Err == nil || empty.ExitCode != -1 {
		t.Fatalf("expected empty argv error, got %+v", empty)
	}

	ok := loc.Run(context.Background(), Command{
		Args:    []string{"echo", "krewire-gotest"},
		Timeout: 5 * time.Second,
	})
	if ok.Err != nil || ok.ExitCode != 0 {
		t.Fatalf("unexpected echo failure: %+v", ok)
	}
	if len(ok.Output) == 0 {
		t.Fatal("expected captured output")
	}

	bad := loc.Run(context.Background(), Command{
		Args: []string{"false"},
	})
	if bad.ExitCode == 0 {
		t.Fatalf("expected non-zero exit code from false, got %+v", bad)
	}
}
