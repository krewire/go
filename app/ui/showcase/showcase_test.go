package showcase

import (
	"strings"
	"testing"
)

func TestRenderBanner(t *testing.T) {
	got := RenderBanner("Krewire UI")
	if !strings.Contains(got, "kui-card") || !strings.Contains(got, "Krewire UI") {
		t.Fatalf("unexpected banner HTML: %q", got)
	}
}
