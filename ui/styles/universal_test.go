package styles_test

import (
	"strings"
	"testing"

	"go.krewire.com/ui/styles"
)

func TestUniversalKuiPrefixAndFrameworkCSS(t *testing.T) {
	css := styles.CSS
	for _, want := range []string{
		".btn",
		".btn-primary",
		".card",
		".badge",
		".alert",
		".navbar",
		".topbar",
		".sidebar",
		".chapter",
		".table",
		".track-crumbs",
		".app-shell-v2",
		".page-header",
		".auth-layout",
		".auth-card",
		".otp-digit",
		".command-dialog",
		".dropzone",
		".data-table",
		".log-viewer",
		".status-dot",
		".error-state",
		".toaster",
		".footer",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("styles.CSS missing canonical selector %q", want)
		}
	}
}

func TestExtendedAndArbitraryUtilities(t *testing.T) {
	cases := []struct {
		cls  string
		want string
	}{
		{"kui-text-[11px]", "font-size: 11px;"},
		{"kui-min-h-[44px]", "min-height: 44px;"},
		{"kui-bg-[#0B1F3B]", "background-color: #0B1F3B;"},
		{"kui-grid-cols-[240px_1fr]", "grid-template-columns: 240px 1fr;"},
		{"dark:kui-text-fg-dark", "color: var(--fg);"},
		{"dark:kui-bg-bg-dark-2", "background-color: var(--bg-2);"},
		{"kui-bg-gradient-to-r", "linear-gradient(to right"},
		{"kui-line-clamp-2", "-webkit-line-clamp: 2;"},
		{"kui-sr-only", "position: absolute;"},
		{"kui-tabular-nums", "tabular-nums"},
		{"kui-shadow-glow-primary", "--kui-glow-primary"},
		{"group-hover:text-primary", ".group:hover"},
	}

	for _, tc := range cases {
		rule, ok := styles.ResolveUtilityWithPrefix(tc.cls, styles.DefaultPrefix)
		if !ok {
			t.Errorf("ResolveUtilityWithPrefix(%q) returned ok=false", tc.cls)
			continue
		}
		if !strings.Contains(rule.Declaration, tc.want) && !strings.Contains(rule.Selector, tc.want) {
			t.Errorf("ResolveUtilityWithPrefix(%q) = (%s { %s }), want %q", tc.cls, rule.Selector, rule.Declaration, tc.want)
		}
	}

	// Reject unsafe arbitrary values
	if _, ok := styles.ResolveUtilityWithPrefix("kui-bg-[url(javascript:alert(1))]", styles.DefaultPrefix); ok {
		t.Error("expected unsafe arbitrary value with url() to be rejected")
	}
}
