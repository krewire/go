package log_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/log"
)

func TestStandardLoggerLevelsAndPanic(t *testing.T) {
	var buf bytes.Buffer
	sl := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	var logger log.Log = log.New(sl)

	ctx := log.WithCorrelation(context.Background(), "req-42", "trace-9")
	scoped := logger.WithContext(ctx).With("component", "kernel")

	scoped.Debug("dbg")
	scoped.Info("ready")
	scoped.Warning("slow")
	scoped.Error("failed")
	scoped.Critical("outage")

	out := buf.String()
	for _, want := range []string{`"req-42"`, `"component":"kernel"`, `"msg":"dbg"`, `"msg":"ready"`, `"msg":"slow"`, `"msg":"failed"`, `"severity":"critical"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %s in log output: %s", want, out)
		}
	}

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected Panic to panic")
		}
		if !strings.Contains(buf.String(), `"severity":"panic"`) {
			t.Fatalf("expected panic severity log before panic: %s", buf.String())
		}
	}()
	scoped.Panic("unrecoverable")
}
