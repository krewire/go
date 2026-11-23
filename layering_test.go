package auth_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func repoDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "auth", "go.mod")); err == nil {
		return filepath.Join(dir, "auth")
	}
	return dir
}

// TestLayering verifies downward-only dependencies across auth monorepo subsystems.
func TestLayering(t *testing.T) {
	root := repoDir(t)
	fset := token.NewFileSet()

	// Core domain subsystems must never import high-level transport middleware, cmd, or internal app wiring
	bannedInLeaf := map[string][]string{
		"identity": {"github.com/krewire/auth/pkg/middleware", "github.com/krewire/auth/cmd", "github.com/krewire/auth/internal"},
		"rbac":     {"github.com/krewire/auth/pkg/middleware", "github.com/krewire/auth/cmd", "github.com/krewire/auth/internal"},
		"audit":    {"github.com/krewire/auth/pkg/middleware", "github.com/krewire/auth/cmd", "github.com/krewire/auth/internal"},
		"state":    {"github.com/krewire/auth/pkg/middleware", "github.com/krewire/auth/pkg/webauth", "github.com/krewire/auth/cmd", "github.com/krewire/auth/internal"},
		// delegation sits above identity, rbac and audit, below transports.
		"delegation": {"github.com/krewire/auth/pkg/middleware", "github.com/krewire/auth/pkg/webauth", "github.com/krewire/auth/cmd", "github.com/krewire/auth/internal"},
	}

	err := filepath.Walk(filepath.Join(root, "pkg"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}

		if strings.HasSuffix(path, "_test.go") {
			return nil
		}

		rel, _ := filepath.Rel(root, path)
		parts := strings.Split(rel, string(os.PathSeparator))
		if len(parts) < 2 {
			return nil
		}
		subsystem := parts[1]

		banned, exists := bannedInLeaf[subsystem]
		if !exists {
			return nil
		}

		node, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Fatalf("failed to parse %s: %v", path, parseErr)
		}

		for _, imp := range node.Imports {
			val, _ := strconv.Unquote(imp.Path.Value)
			for _, b := range banned {
				if strings.HasPrefix(val, b) {
					t.Errorf("layering violation in %s: subsystem %q must not import %q", rel, subsystem, val)
				}
			}
		}

		return nil
	})

	if err != nil {
		t.Fatalf("failed walking pkg directory: %v", err)
	}
}
