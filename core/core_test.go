package core_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/core"
)

func TestUnifiedCore(t *testing.T) {
	if _, err := core.ParseEnv("production"); err != nil {
		t.Fatalf("ParseEnv: %v", err)
	}
	ctx := core.WithCorrelation(context.Background(), "req-1", "trace-1")
	reqID, traceID := core.CorrelationFrom(ctx)
	if reqID != "req-1" || traceID != "trace-1" {
		t.Fatalf("unexpected correlation: %q %q", reqID, traceID)
	}
	if core.NewMemoryFS() == nil {
		t.Fatal("expected MemoryFS")
	}
	if _, err := core.CleanPath("/tmp/root", "a/b.txt"); err != nil {
		t.Fatalf("CleanPath: %v", err)
	}
}
