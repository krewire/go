package book

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplatesOverride(t *testing.T) {
	dir := t.TempDir()
	customNav := `{{define "navbar"}}<header class="custom-nav">Custom Navbar</header>{{end}}`
	if err := os.WriteFile(filepath.Join(dir, "navbar.tmpl"), []byte(customNav), 0o644); err != nil {
		t.Fatal(err)
	}

	tmpl, err := parseTemplatesWithOverrides(dir)
	if err != nil {
		t.Fatalf("parseTemplatesWithOverrides error: %v", err)
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "navbar", nil); err != nil {
		t.Fatalf("ExecuteTemplate(navbar) error: %v", err)
	}
	if !strings.Contains(buf.String(), "Custom Navbar") {
		t.Errorf("navbar = %q, want custom override", buf.String())
	}

	// Non-overridden partials still fall back to built-in defaults.
	if tmpl.Lookup("footer") == nil || tmpl.Lookup("sidebar") == nil {
		t.Errorf("expected built-in footer and sidebar templates to remain available")
	}
}
