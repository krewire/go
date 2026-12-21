package tui_test

import (
	"bytes"
	"strings"
	"testing"

	fwtui "pkg.krewire.com/go/app/tui"
)

func TestTUIBannerAndTerminal(t *testing.T) {
	if fwtui.Terminal() == nil {
		t.Fatal("expected non-nil Terminal")
	}
	var buf bytes.Buffer
	fwtui.Banner(&buf, "krewire-svc", "production", ":8080", "Service started")
	out := buf.String()
	if !strings.Contains(out, "krewire-svc") || !strings.Contains(out, "Service started") {
		t.Fatalf("unexpected banner output: %q", out)
	}
}
