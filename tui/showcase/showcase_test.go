package showcase

import (
	"bytes"
	"strings"
	"testing"

	"pkg.krewire.com/go/tui/core"
)

func TestAppInfoAndDemo(t *testing.T) {
	var out bytes.Buffer
	if code := BuildApp(&out).Run([]string{"info"}); code != tui.ExitCodeSuccess {
		t.Fatalf("Run(info) = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "krewire-tui") {
		t.Fatalf("unexpected info output: %q", out.String())
	}

	out.Reset()
	if code := BuildApp(&out).Run([]string{"demo"}); code != tui.ExitCodeSuccess {
		t.Fatalf("Run(demo) = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "Prompt Suite") || !strings.Contains(out.String(), "100%") {
		t.Fatalf("unexpected demo output: %q", out.String())
	}
}
