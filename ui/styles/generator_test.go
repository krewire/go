package styles_test

import (
	"strings"
	"testing"

	"pkg.krewire.com/go/ui/styles"
)

func TestResolveUtility_ExpandedUtilities(t *testing.T) {
	tests := []struct {
		class    string
		wantSel  string
		wantDecl string
		wantMed  string
	}{
		// Sizing & Fractions
		{class: "w-1/2", wantSel: `.w-1\/2`, wantDecl: "width: 50%;"},
		{class: "w-3/4", wantSel: `.w-3\/4`, wantDecl: "width: 75%;"},
		{class: "w-8", wantSel: `.w-8`, wantDecl: "width: 2rem;"},
		{class: "h-screen", wantSel: `.h-screen`, wantDecl: "height: 100vh;"},
		{class: "size-8", wantSel: `.size-8`, wantDecl: "width: 2rem; height: 2rem;"},
		{class: "max-w-3xl", wantSel: `.max-w-3xl`, wantDecl: "max-width: 48rem;"},
		{class: "min-h-screen", wantSel: `.min-h-screen`, wantDecl: "min-height: 100vh;"},

		// Grid & Flex Alignments
		{class: "self-center", wantSel: `.self-center`, wantDecl: "align-self: center;"},
		{class: "justify-items-center", wantSel: `.justify-items-center`, wantDecl: "justify-items: center;"},
		{class: "col-span-full", wantSel: `.col-span-full`, wantDecl: "grid-column: 1 / -1;"},
		{class: "row-span-2", wantSel: `.row-span-2`, wantDecl: "grid-row: span 2 / span 2;"},

		// Insets & Positioning
		{class: "inset-x-0", wantSel: `.inset-x-0`, wantDecl: "left: 0px; right: 0px;"},
		{class: "top-1/2", wantSel: `.top-1\/2`, wantDecl: "top: 50%;"},
		{class: "z-30", wantSel: `.z-30`, wantDecl: "z-index: 30;"},

		// Negative margins
		{class: "-mt-4", wantSel: `.-mt-4`, wantDecl: "margin-top: -1rem;"},
		{class: "-mx-2", wantSel: `.-mx-2`, wantDecl: "margin-left: -0.5rem; margin-right: -0.5rem;"},

		// Glassmorphism & Effects
		{class: "backdrop-blur-md", wantSel: `.backdrop-blur-md`, wantDecl: "backdrop-filter: blur(12px); -webkit-backdrop-filter: blur(12px);"},
		{class: "bg-surface-glass", wantSel: `.bg-surface-glass`, wantDecl: "background: var(--surface-glass, rgba(255, 255, 255, 0.78)); backdrop-filter: blur(12px) saturate(160%); -webkit-backdrop-filter: blur(12px) saturate(160%);"},
		{class: "border-glass", wantSel: `.border-glass`, wantDecl: "border: 1px solid var(--border-glass, rgba(226, 222, 212, 0.75));"},

		// Rings & Outlines
		{class: "ring-2", wantSel: `.ring-2`, wantDecl: "box-shadow: 0 0 0 2px var(--ring, rgba(16, 185, 129, 0.4));"},
		{class: "outline-none", wantSel: `.outline-none`, wantDecl: "outline: 2px solid transparent; outline-offset: 2px;"},

		// Opacity & Transforms
		{class: "opacity-75", wantSel: `.opacity-75`, wantDecl: "opacity: 0.75;"},
		{class: "scale-105", wantSel: `.scale-105`, wantDecl: "transform: scale(1.05);"},
		{class: "rotate-45", wantSel: `.rotate-45`, wantDecl: "transform: rotate(45deg);"},
		{class: "-rotate-45", wantSel: `.-rotate-45`, wantDecl: "transform: rotate(-45deg);"},

		// Colors
		{class: "text-primary-content", wantSel: `.text-primary-content`, wantDecl: "color: var(--primary-content, #ffffff);"},
		{class: "text-success", wantSel: `.text-success`, wantDecl: "color: var(--success, #10b981);"},
		{class: "bg-subtle", wantSel: `.bg-subtle`, wantDecl: "background-color: var(--surface-subtle, var(--bg-2));"},

		// Prefixes & Responsive
		{class: "md:w-1/2", wantSel: `.md\:w-1\/2`, wantDecl: "width: 50%;", wantMed: "min-width: 768px"},
		{class: "hover:scale-105", wantSel: `.hover\:scale-105:hover`, wantDecl: "transform: scale(1.05);"},
		{class: "focus-visible:ring-2", wantSel: `.focus-visible\:ring-2:focus-visible`, wantDecl: "box-shadow: 0 0 0 2px var(--ring, rgba(16, 185, 129, 0.4));"},
		{class: "dark:bg-subtle", wantSel: `[data-theme="dark"] .dark\:bg-subtle, .dark .dark\:bg-subtle`, wantDecl: "background-color: var(--surface-subtle, var(--bg-2));"},
	}

	for _, tt := range tests {
		t.Run(tt.class, func(t *testing.T) {
			r, ok := styles.ResolveUtility(tt.class)
			if !ok {
				t.Fatalf("ResolveUtility(%q) returned false, expected true", tt.class)
			}
			if r.Selector != tt.wantSel {
				t.Errorf("selector mismatch for %q: got %q, want %q", tt.class, r.Selector, tt.wantSel)
			}
			if r.Declaration != tt.wantDecl {
				t.Errorf("declaration mismatch for %q: got %q, want %q", tt.class, r.Declaration, tt.wantDecl)
			}
			if tt.wantMed != "" && r.Media != tt.wantMed {
				t.Errorf("media mismatch for %q: got %q, want %q", tt.class, r.Media, tt.wantMed)
			}
		})
	}
}

func TestGenerateStaticUtilities(t *testing.T) {
	out := styles.GenerateStaticUtilities()
	if len(out) == 0 {
		t.Fatal("GenerateStaticUtilities() returned empty string")
	}

	mustContain := []string{
		".flex { display: flex; }",
		".items-center { align-items: center; }",
		".justify-between { justify-content: space-between; }",
		".w-full { width: 100%; }",
		".w-1\\/2 { width: 50%; }",
		".h-full { height: 100%; }",
		".p-4 { padding: 1rem; }",
		".m-auto { margin: auto; }",
		".backdrop-blur-md { backdrop-filter: blur(12px); -webkit-backdrop-filter: blur(12px); }",
		".bg-surface-glass {",
		".border-glass {",
		".ring-2 {",
		".opacity-75 { opacity: 0.75; }",
	}

	for _, token := range mustContain {
		if !strings.Contains(out, token) {
			t.Errorf("GenerateStaticUtilities missing token: %s", token)
		}
	}
}
