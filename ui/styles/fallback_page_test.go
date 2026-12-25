package styles

import (
	"strings"
	"testing"
)

func TestFallbackPageStyles(t *testing.T) {
	if !strings.Contains(StatusPageCSS, ".card") || !strings.Contains(StatusPageCSS, ".btn-primary") {
		t.Error("StatusPageCSS must define .card and .btn-primary")
	}
	if !strings.Contains(RegistryPageCSS, "table") || !strings.Contains(RegistryPageCSS, "code") {
		t.Error("RegistryPageCSS must define table and code styles")
	}
}
