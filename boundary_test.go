package cloud_test

import (
	"bufio"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// forbiddenProductModules lists Krewire product modules that Cloud must never
// depend on. Cloud is a horizontal platform capability: Forge/Panel and Dash may
// consume Cloud, but Cloud must build and run without either of them.
// See docs/platform-capability.md.
var forbiddenProductModules = []string{
	"github.com/krewire/forge",
	"github.com/krewire/panel",
	"github.com/krewire/dash",
}

// isForbiddenImport reports whether path is a forbidden module or one of its packages.
func isForbiddenImport(path string) (string, bool) {
	for _, mod := range forbiddenProductModules {
		if path == mod || strings.HasPrefix(path, mod+"/") {
			return mod, true
		}
	}
	return "", false
}

func TestIsForbiddenImport(t *testing.T) {
	cases := map[string]bool{
		"github.com/krewire/forge":            true,
		"github.com/krewire/forge/pkg/api":    true,
		"github.com/krewire/panel":            true,
		"github.com/krewire/panel/pkg/server": true,
		"github.com/krewire/dash":             true,
		"github.com/krewire/dash/pkg/deploy":  true,
		"github.com/krewire/dashboard":        false,
		"github.com/krewire/panelkit":         false,
		"github.com/krewire/auth/pkg/rbac":    false,
		"github.com/krewire/cloud/pkg/api":    false,
	}
	for path, want := range cases {
		if _, got := isForbiddenImport(path); got != want {
			t.Errorf("isForbiddenImport(%q) = %v, want %v", path, got, want)
		}
	}
}

// TestBoundary_NoPanelOrDashInGoMod asserts go.mod neither requires nor
// replaces the Panel or Dash modules.
func TestBoundary_NoPanelOrDashInGoMod(t *testing.T) {
	f, err := os.Open(filepath.Join(repoDir(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	line := 0
	for scanner.Scan() {
		line++
		text := scanner.Text()
		if i := strings.Index(text, "//"); i >= 0 {
			text = text[:i]
		}
		for _, field := range strings.Fields(text) {
			if mod, bad := isForbiddenImport(field); bad {
				t.Errorf("go.mod:%d references %s; Cloud must not depend on Panel or Dash", line, mod)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
}

// TestBoundary_NoPanelOrDashImports scans every Go source file in the module
// (including tests) for direct imports of Panel or Dash packages.
func TestBoundary_NoPanelOrDashImports(t *testing.T) {
	root := repoDir(t)
	fset := token.NewFileSet()

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules" || name == "bin") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Errorf("failed to parse %s: %v", path, parseErr)
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		for _, imp := range file.Imports {
			val, _ := strconv.Unquote(imp.Path.Value)
			if mod, bad := isForbiddenImport(val); bad {
				t.Errorf("%s imports %q; Cloud must not depend on %s", rel, val, mod)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failed walking module: %v", err)
	}
}

// TestBoundary_NoPanelOrDashTransitiveDeps asks the Go toolchain for the full
// build graph (including test dependencies) and fails if Panel or Dash is
// reachable through any dependency, such as a package from Auth or core.
func TestBoundary_NoPanelOrDashTransitiveDeps(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping transitive dependency scan in short mode")
	}
	cmd := exec.Command("go", "list", "-deps", "-test", "./...")
	cmd.Dir = repoDir(t)
	out, err := cmd.Output()
	if err != nil {
		var stderr string
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = string(ee.Stderr)
		}
		t.Fatalf("go list -deps -test ./... failed: %v\n%s", err, stderr)
	}
	for _, pkg := range strings.Fields(string(out)) {
		if mod, bad := isForbiddenImport(pkg); bad {
			t.Errorf("package %q from %s is in Cloud's build graph", pkg, mod)
		}
	}
}
