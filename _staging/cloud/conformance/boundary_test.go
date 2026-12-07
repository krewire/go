package cloud_test

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// forbiddenProductModules lists Krewire product modules that Cloud must never
// depend on. Cloud is a horizontal platform capability: Dash may
// consume Cloud, but Cloud must build and run without it.
// See docs/platform-capability.md.
var forbiddenProductModules = []string{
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
		"github.com/krewire/dash":               true,
		"github.com/krewire/dash/pkg/deploy":    true,
		"github.com/krewire/dashboard":          false,
		"github.com/krewire/services/auth/rbac": false,
		"github.com/krewire/services/cloud/api": false,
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
	_ = filepath.WalkDir(repoDir(t), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "go.mod" {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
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
					t.Errorf("%s:%d references %s; Cloud must not depend on Panel or Dash", filepath.Base(filepath.Dir(path)), line, mod)
				}
			}
		}
		return nil
	})
}

func TestBoundary_NoPanelOrDashTransitiveDeps(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping transitive dependency scan in short mode")
	}
	cmd := exec.Command("go", "list", "-deps", "-test", "./...")
	cmd.Dir = filepath.Join(repoDir(t), "server")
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
