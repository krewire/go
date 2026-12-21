package styles

import (
	"strings"
	"testing"
)

func TestPurgeCSS(t *testing.T) {
	raw := `
:root { --bg: #fff; }
.used { color: red; }
.unused { color: blue; }
@media (min-width: 768px) {
	.used { display: grid; }
	.unused-md { display: none; }
}
@media (min-width: 1024px) {
	.only-unused { padding: 1rem; }
}
`
	out := PurgeCSS(raw, map[string]bool{"used": true})

	for _, want := range []string{":root", ".used { color: red; }", ".used { display: grid; }"} {
		if !strings.Contains(out, want) {
			t.Errorf("PurgeCSS missing %q in:\n%s", want, out)
		}
	}
	for _, forbid := range []string{".unused", ".unused-md", ".only-unused", "min-width: 1024px"} {
		if strings.Contains(out, forbid) {
			t.Errorf("PurgeCSS should have dropped %q in:\n%s", forbid, out)
		}
	}
}

func TestCompileClassesPurgesUnusedComponents(t *testing.T) {
	out := CompileClasses([]string{"flex", "p-4", "footer"})
	if !strings.Contains(out, ".footer") {
		t.Errorf("expected .footer in compiled output")
	}
	for _, forbid := range []string{".auth-card", ".docs-layout", ".otp-group"} {
		if strings.Contains(out, forbid) {
			t.Errorf("expected unused component %s to be purged", forbid)
		}
	}
}

func TestResolveJITUtility(t *testing.T) {
	tests := []struct {
		cls      string
		wantDecl string
		wantSel  string
	}{
		{"bg-primary/20", "background-color: color-mix(in srgb, var(--primary) 20%, transparent);", `.bg-primary\/20`},
		{"grid-cols-[200px_1fr]", "grid-template-columns: 200px 1fr;", `.grid-cols-\[200px_1fr\]`},
		{"bg-[#123456]", "background-color: #123456;", `.bg-\[\#123456\]`},
		{"data-[state=open]:block", "", `[state=open]`},
	}
	for _, tt := range tests {
		r, ok := ResolveJITUtility(tt.cls, "")
		if tt.cls == "data-[state=open]:block" {
			// "block" is handled by ResolveUtilityWithPrefix; skip here.
			continue
		}
		if !ok {
			t.Fatalf("ResolveJITUtility(%q) returned false", tt.cls)
		}
		if tt.wantDecl != "" && r.Declaration != tt.wantDecl {
			t.Errorf("ResolveJITUtility(%q).Declaration = %q, want %q", tt.cls, r.Declaration, tt.wantDecl)
		}
		if !strings.Contains(r.Selector, tt.wantSel) {
			t.Errorf("ResolveJITUtility(%q).Selector = %q, want substring %q", tt.cls, r.Selector, tt.wantSel)
		}
	}
}

func TestDetectMissingClasses(t *testing.T) {
	css := `.flex { display: flex; } .text-\[11px\] { font-size: 11px; } .icon-box { display: grid; }`
	missing := DetectMissingClasses([]string{"flex", "text-[11px]", "kui-icon-box", "nonexistent-cls", "another-miss"}, css)
	if len(missing) != 2 || missing[0] != "another-miss" || missing[1] != "nonexistent-cls" {
		t.Fatalf("DetectMissingClasses = %v, want [another-miss nonexistent-cls]", missing)
	}
}
