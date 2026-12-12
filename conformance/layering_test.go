// Architecture guards for the core workspace.
//
// The rules live in conformance/architecture.json and are enforced by the
// reusable analyzer in conformance/archcheck (also runnable without go test:
// `go run ./conformance/cmd/archcheck`). The earlier hand-written guards in
// this file matched pre-multi-module `pkg/` prefixes and had become vacuous
// (docs/foundation/phase0/drift-baseline.md F3); their intent is now carried
// by rules ARCH-L001…L005 and ARCH-P001 (ref #161, #166).
package krewire_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krewire/krewire/conformance/archcheck"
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

// TestPlantedWebImportsAreCaught proves the web isolation rules are live: the
// guards they replaced matched a stale path prefix and passed on anything.
func TestPlantedWebImportsAreCaught(t *testing.T) {
	c, _ := loadContract(t)
	root := t.TempDir()
	for _, u := range c.CoreUnits() {
		if err := os.MkdirAll(filepath.Join(root, u.Dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.27.3\n\nuse ./web\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "package web\n\nimport (\n\t_ \"github.com/krewire/krewire/cloud\"\n\t_ \"github.com/krewire/krewire/orm/query\"\n)\n"
	if err := os.WriteFile(filepath.Join(root, "web", "planted.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	c.Exceptions = nil // the cloud edge is excepted for web/gateway until EXC-021 is remediated
	rep, err := c.Scan(root, archcheck.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range rep.Findings {
		if f.Rule == "ARCH-L004" && f.Severity == "error" && f.Pos.File == "web/planted.go" {
			got[f.Target] = true
		}
	}
	for _, want := range []string{"github.com/krewire/krewire/cloud", "github.com/krewire/krewire/orm/query"} {
		if !got[want] {
			t.Errorf("import of %s from web was not reported; findings: %v", want, got)
		}
	}
}

// modulePath is the import prefix shared by every core module.
func modulePath(t *testing.T, _ string) string {
	t.Helper()
	return "github.com/krewire/krewire"
}
