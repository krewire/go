package styles_test

import (
	"strings"
	"testing"

	"pkg.krewire.com/go/ui/styles"
)

func TestStylesheetContainsCoreTokens(t *testing.T) {
	css := styles.CSS
	if len(css) == 0 {
		t.Fatal("styles.CSS is empty")
	}

	essentialTokens := []string{
		"--primary",
		"--secondary",
		"--accent",
		"--bg",
		"--fg",
		"--border",
		"--pop-border",
		"--pop-shadow",
		"--ui-font-sans",
		"--ui-font-mono",
		"--ui-space-4",
		"--ui-radius",
		"[data-theme=\"dark\"]",
		".card",
		".badge",
		".border-pop",
		"--duration-normal",
		"fade-in",
		"pop-in",
		".animate-in",
		".animate-out",
		"[data-state=\"open\"]",
		"--ui-container-px-sm",
		"--ui-container-px-md",
		"--ui-container-px-lg",
		"--ui-section-py-sm",
		"--ui-section-py-md",
		"--ui-section-py-lg",
		".container-fluid",
		".section-py",
		".sm\\:p-4",
		".md\\:py-6",
		".lg\\:gap-8",
		".xl\\:m-auto",
		".btn",
		".btn-primary",
		".btn-sso",
		".table-wrapper",
		".table",
		".alert",
		".alert-error",
		".metric-card",
		".top-bar",
		".brand-badge",
		"--surface",
		"--accent-cyan",
	}

	for _, token := range essentialTokens {
		if !strings.Contains(css, token) {
			t.Errorf("styles.CSS missing expected token or selector: %s", token)
		}
	}
}

func TestButtonSizeClassesShareBaseBorderRadius(t *testing.T) {
	if !strings.Contains(styles.CSS, "clamp(6px, calc((var(--btn-pad-y) * 2 + var(--btn-font) * var(--btn-lh)) * 0.24), 12px)") {
		t.Fatal("expected proportional button border-radius formula in styles.CSS")
	}
	for _, rule := range []string{
		".btn-xs { --btn-pad-y: 0.25rem; --btn-pad-x: 0.5rem; --btn-font: 0.75rem; }",
		".btn-sm { --btn-pad-y: 0.375rem; --btn-pad-x: 0.75rem; --btn-font: 0.8125rem; }",
		".btn-md { --btn-pad-y: 0.5rem; --btn-pad-x: 1rem; --btn-font: 0.875rem; }",
		".btn-lg { --btn-pad-y: 0.625rem; --btn-pad-x: 1.25rem; --btn-font: 1rem; }",
	} {
		if !strings.Contains(styles.CSS, rule) {
			t.Errorf("expected proportional button size variables rule: %s", rule)
		}
	}
}
