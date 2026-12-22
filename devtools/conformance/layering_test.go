// Architecture guards for the core workspace.
//
// The rules live in devtools/conformance/architecture.json and
// docs/foundation/dependency-policy.md, and are enforced by the reusable
// analyzer in devtools/conformance/archcheck (also runnable without go test:
// `go run ./devtools/conformance/cmd/archcheck` from the repository root).
// The earlier hand-written guards in this file matched pre-multi-module
// `pkg/` prefixes and had become vacuous (docs/foundation/phase0/drift-baseline.md
// F3); their intent is now carried by rules ARCH-L001…L006 and
// ARCH-P001…P002 (ref #161, #166, krewire/krewire#1, #2).
package krewire_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/devtools/conformance/archcheck"
)

// repoRoot walks up from the current package to the directory holding go.work.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.work found above %s", dir)
		}
		dir = parent
	}
}

// TestArchitectureAnalyzer runs a full scan of the workspace against the
// contract and fails on any blocking finding, including expired or stale
// exceptions. Excepted findings are logged so they stay visible.
func TestArchitectureAnalyzer(t *testing.T) {
	c, root := loadContract(t)
	rep, err := c.Scan(root, archcheck.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Files == 0 || rep.Edges == 0 {
		t.Fatalf("analyzer inspected %d files and %d edges; the guard did not run", rep.Files, rep.Edges)
	}
	var b strings.Builder
	_ = rep.WriteText(&b)
	if rep.Blocking > 0 {
		t.Fatalf("architecture violations:\n%s", b.String())
	}
	t.Logf("%d files, %d edges, %d excepted, %d warnings", rep.Files, rep.Edges, rep.Excepted, rep.Warnings)
}

// TestPlantedImportsAreCaught proves the policy rules are live against the
// real contract (layers and units from architecture.json): an upward import
// from the foundation, a third-party utility, and a contract-planted
// forbidden edge are each reported with their own rule, while a same-layer
// import between libraries is accepted (krewire/krewire#1, #2).
func TestPlantedImportsAreCaught(t *testing.T) {
	c, _ := loadContract(t)
	root := t.TempDir()
	var work strings.Builder
	work.WriteString("go 1.27.3\n\nuse (\n")
	for _, u := range c.CoreUnits() {
		if err := os.MkdirAll(filepath.Join(root, u.Dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, u.Dir, "go.mod"), []byte("module "+u.Path+"\n\ngo 1.27.3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		work.WriteString("\t./" + u.Dir + "\n")
	}
	work.WriteString(")\n")
	files := map[string]string{
		"go.work":       work.String(),
		"core/up.go":    "package core\n\nimport _ \"pkg.krewire.com/go/web/server\"\n",
		"web/peer.go":   "package web\n\nimport (\n\t_ \"pkg.krewire.com/go/ui/components\"\n\t_ \"pkg.krewire.com/go/data/orm/query\"\n)\n",
		"web/yaml.go":   "package web\n\nimport _ \"gopkg.in/yaml.v3\"\n",
		"ui/ui.go":      "package ui\n",
		"data/data.go":  "package data\n",
		"cloud/c.go":    "package cloud\n",
		"devtools/d.go": "package devtools\n",
	}
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c.Exceptions = nil
	c.Drivers = nil
	c.ForbiddenEdges = append(c.ForbiddenEdges, archcheck.ForbiddenEdge{From: "pkg.krewire.com/go/web",
		To: "pkg.krewire.com/go/data/orm", Rationale: "planted by the test"})
	rep, err := c.Scan(root, archcheck.Options{Eval: archcheck.EvalOptions{Partial: true}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range rep.Findings {
		if f.Severity == "error" {
			got[f.Rule+" "+f.Importer+" -> "+f.Target] = true
		}
	}
	for _, want := range []string{
		"ARCH-L001 pkg.krewire.com/go/core -> pkg.krewire.com/go/web/server",
		"ARCH-L004 pkg.krewire.com/go/web -> pkg.krewire.com/go/data/orm/query",
		"ARCH-P001 pkg.krewire.com/go/web -> gopkg.in/yaml.v3",
	} {
		if !got[want] {
			t.Errorf("not reported: %s; findings: %v", want, got)
		}
	}
	for f := range got {
		if strings.Contains(f, "-> pkg.krewire.com/go/ui/components") {
			t.Errorf("same-layer import web -> ui was rejected: %s", f)
		}
	}
}

// modulePath is the import prefix shared by every core module.
func modulePath(t *testing.T, _ string) string {
	t.Helper()
	return "github.com/krewire/go"
}
