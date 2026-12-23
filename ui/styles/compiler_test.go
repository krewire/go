package styles_test

import (
	"strings"
	"testing"

	"pkg.krewire.com/go/ui/styles"
)

func TestScanner_ExtractClasses(t *testing.T) {
	sample := `<div class="flex items-center justify-between p-4 bg-surface text-fg">
		{{class "btn" .Variant "primary" .Size "md"}}
		<span class="badge badge-green text-xs font-semibold">Active</span>
		<button class="hover:bg-primary sm:flex-col dark:bg-bg" data-kui-component="Button">Click</button>
	</div>`

	classes := styles.ScanSource(sample)
	classMap := make(map[string]bool)
	for _, c := range classes {
		classMap[c] = true
	}

	expected := []string{
		"flex", "items-center", "justify-between", "p-4", "bg-surface", "text-fg",
		"btn", "badge", "badge-green", "text-xs", "font-semibold",
		"hover:bg-primary", "sm:flex-col", "dark:bg-bg", "button",
	}

	for _, exp := range expected {
		if !classMap[exp] {
			t.Errorf("expected scanned class %q, not found in %v", exp, classes)
		}
	}
}

func TestCompiler_TreeShaking_OnDemand(t *testing.T) {
	classes := []string{
		"flex",
		"items-center",
		"p-4",
		"sm:flex",
		"btn",
		"btn-primary",
		"hover:bg-primary",
		"dark:bg-surface",
	}

	c := styles.NewCompiler()
	out := c.GenerateCSS(classes)

	// 1. Used classes must be present
	mustHave := []string{
		".flex { display: flex; }",
		".items-center { align-items: center; }",
		".p-4 { padding: 1rem; }",
		".btn {",
		".btn-primary",
		"@media (min-width: 640px)",
		".sm\\:flex { display: flex; }",
		".hover\\:bg-primary:hover { background-color: var(--primary); }",
		"[data-theme=\"dark\"] .dark\\:bg-surface",
	}

	for _, token := range mustHave {
		if !strings.Contains(out, token) {
			t.Errorf("expected output to contain %q, but was missing", token)
		}
	}

	// 2. Unused classes must NOT be present (tree-shaken!)
	mustNotHave := []string{
		".grid-cols-12",
		".p-24",
		".text-5xl",
		".col-span-8",
		".w-fit",
	}

	for _, token := range mustNotHave {
		if strings.Contains(out, token) {
			t.Errorf("expected unused class %q to be purged from output", token)
		}
	}
}

func TestCompiler_SemanticComponents(t *testing.T) {
	c := styles.NewCompiler()
	// Only btn is used
	out := c.GenerateCSS([]string{"btn", "btn-primary"})
	if !strings.Contains(out, ".btn {") {
		t.Error("expected .btn in output")
	}
	// Card was not used, should not be included
	if strings.Contains(out, ".card {") {
		t.Error("expected .card to be omitted when not used")
	}
}

func TestCompiler_ScopedPrefix(t *testing.T) {
	// Default prefix-free ("")
	c := styles.NewCompiler()
	out := c.GenerateCSS([]string{"flex", "md:grid-cols-2", "hover:bg-subtle", "md:text-lg"})
	for _, want := range []string{
		".flex { display: flex; }",
		".md\\:grid-cols-2 { grid-template-columns: repeat(2, minmax(0, 1fr)); }",
		".hover\\:bg-subtle:hover { background-color: var(--surface-subtle, var(--bg-2)); }",
		".md\\:text-lg {",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("default prefix-free: expected %q in CSS output", want)
		}
	}

	// Opt-in prefix "kui-"
	kui := styles.NewCompiler(styles.WithPrefix("kui-"))
	outKui := kui.GenerateCSS([]string{"kui-flex", "md:kui-grid-cols-2", "hover:kui-bg-subtle", "kui-md:text-lg"})
	for _, want := range []string{
		".kui-flex { display: flex; }",
		".md\\:kui-grid-cols-2 { grid-template-columns: repeat(2, minmax(0, 1fr)); }",
		".hover\\:kui-bg-subtle:hover { background-color: var(--surface-subtle, var(--bg-2)); }",
		".kui-md\\:text-lg {",
	} {
		if !strings.Contains(outKui, want) {
			t.Errorf("opt-in kui- prefix: expected %q in CSS output", want)
		}
	}

	// Custom prefix "acme-"
	custom := styles.NewCompiler(styles.WithPrefix("acme-"))
	outCustom := custom.GenerateCSS([]string{"acme-flex", "acme-text-primary"})
	for _, want := range []string{
		".acme-flex { display: flex; }",
		".acme-text-primary { color: var(--primary); }",
	} {
		if !strings.Contains(outCustom, want) {
			t.Errorf("custom acme- prefix: expected %q in CSS output", want)
		}
	}
}

func TestCompiler_CompletedUtilities(t *testing.T) {
	c := styles.NewCompiler()
	out := c.GenerateCSS([]string{
		"gap-x-4",
		"gap-y-2",
		"gap-y-3",
		"code-inline",
		"bg-bg-2",
		"bg-card",
		"border-border-subtle",
		"animate-pulse",
		"animate-spin",
		"bg-primary/20",
		"bg-success/20",
	})
	if strings.Contains(out, "`") || strings.Contains(out, "c.prefix") {
		t.Fatalf("generated CSS contains unexpanded Go template syntax")
	}
	for _, want := range []string{
		".gap-x-4 { column-gap: 1rem; }",
		".gap-y-2 { row-gap: 0.5rem; }",
		".gap-y-3 { row-gap: 0.75rem; }",
		".code-inline {",
		".bg-bg-2 { background-color: var(--bg-2); }",
		".bg-card { background-color: var(--card, var(--surface)); }",
		".border-border-subtle { border-color: var(--border-subtle, var(--border)); }",
		".animate-pulse { animation: pulse 2s cubic-bezier(0.4, 0, 0.6, 1) infinite; }",
		".animate-spin { animation: spin 1s linear infinite; }",
		"@keyframes pulse {",
		"@keyframes spin {",
		".bg-primary\\/20 { background-color: color-mix(in srgb, var(--primary) 20%, transparent); }",
		".bg-success\\/20 { background-color: color-mix(in srgb, var(--success, #10b981) 20%, transparent); }",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in CSS output", want)
		}
	}
}
