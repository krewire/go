package archcheck_test

import (
	"os"
	"path/filepath"
	"testing"

	"pkg.krewire.com/go/devtools/conformance/archcheck"
)

func writeGoFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestScan_AllowsStdlibDownwardSameLayerAndOfficialDriver(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, root, "core/errors/errors.go", "package errors\nimport \"errors\"\nvar _ = errors.New\n")
	writeGoFile(t, root, "web/server/server.go", "package server\nimport (\n\t\"net/http\"\n\t\"pkg.krewire.com/go/core/errors\"\n\t\"pkg.krewire.com/go/ui/components\"\n)\nvar _ = http.ErrBodyNotAllowed\nvar _ = errors.New\nvar _ = components.Render\n")
	writeGoFile(t, root, "ui/components/button.go", "package components\nimport \"pkg.krewire.com/go/core/errors\"\nvar _ = errors.New\nfunc Render() {}\n")
	writeGoFile(t, root, "data/sqlite/sqlite.go", "package sqlite\nimport _ \"modernc.org/sqlite\"\n")

	violations, err := archcheck.Scan(root, archcheck.DefaultContract())
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations, got %v", violations)
	}
}

func TestScan_RejectsUpwardCyclesPeersAndUnapprovedThirdParty(t *testing.T) {
	root := t.TempDir()
	// Upward import: core (L1) -> web (L2)
	writeGoFile(t, root, "core/bad/bad.go", "package bad\nimport \"pkg.krewire.com/go/web/server\"\n")
	// Peer import: web -> krew
	writeGoFile(t, root, "web/peer/peer.go", "package peer\nimport \"github.com/krewire/krew/core/cli\"\n")
	// Same-layer cycle: ai <-> mcp (prod)
	writeGoFile(t, root, "ai/a/a.go", "package a\nimport \"pkg.krewire.com/go/mcp/b\"\n")
	writeGoFile(t, root, "mcp/b/b.go", "package b\nimport \"pkg.krewire.com/go/ai/a\"\n")
	// Test-closed cycle: cloud/c -> api/d (prod), api/d -> cloud/c (test)
	writeGoFile(t, root, "cloud/c/c.go", "package c\nimport \"pkg.krewire.com/go/api/d\"\n")
	writeGoFile(t, root, "api/d/d_test.go", "package d_test\nimport \"pkg.krewire.com/go/cloud/c\"\n")
	// Official driver outside its adapter package
	writeGoFile(t, root, "web/leak/leak.go", "package leak\nimport _ \"modernc.org/sqlite\"\n")
	// Unapproved third-party utility
	writeGoFile(t, root, "web/yaml/yaml.go", "package yaml\nimport \"gopkg.in/yaml.v3\"\n")

	violations, err := archcheck.Scan(root, archcheck.DefaultContract())
	if err != nil {
		t.Fatal(err)
	}

	wantRules := map[string]bool{
		"ARCH-L001": false,
		"ARCH-L002": false,
		"ARCH-L003": false,
		"ARCH-L006": false,
		"ARCH-P001": false,
	}
	for _, v := range violations {
		wantRules[v.Rule] = true
	}
	for rule, found := range wantRules {
		if !found {
			t.Errorf("expected violation for rule %s, got violations: %v", rule, violations)
		}
	}
}

func TestGoWorkspaceLayersAndAcyclicity(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Clean(filepath.Join(dir, "..", "..", ".."))

	c := archcheck.DefaultContract()
	// Pending remediation items tracked in krewire/go#859:
	for _, pkg := range []string{
		"gopkg.in/yaml.v3",
		"golang.org/x/net/html",
		"golang.org/x/net/html/atom",
		"github.com/tdewolff/minify/v2",
		"github.com/tdewolff/minify/v2/css",
		"github.com/tdewolff/minify/v2/js",
		"github.com/disintegration/imaging",
		"github.com/chai2010/webp",
	} {
		c.AllowedThirdParty[pkg] = true
	}

	violations, err := archcheck.Scan(root, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		switch v.Rule {
		case "ARCH-L002", "ARCH-L003":
			t.Errorf("blocking violation: %s", v)
		default:
			t.Logf("audit baseline (tracked in krewire/go#859): %s", v)
		}
	}
}
