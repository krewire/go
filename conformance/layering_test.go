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
	if filepath.Base(dir) == "conformance" {
		return filepath.Dir(dir)
	}
	return dir
}

// TestLayering verifies downward-only dependencies across auth monorepo subsystems.
func TestLayering(t *testing.T) {
	root := repoDir(t)
	fset := token.NewFileSet()

	// Core domain subsystems must never import high-level transport middleware, cmd, or internal app wiring
	bannedInLeaf := map[string][]string{
		"identity": {"github.com/krewire/services/auth/middleware", "github.com/krewire/services/auth/cmd", "github.com/krewire/services/auth/internal"},
		"rbac":     {"github.com/krewire/services/auth/middleware", "github.com/krewire/services/auth/cmd", "github.com/krewire/services/auth/internal"},
		"audit":    {"github.com/krewire/services/auth/middleware", "github.com/krewire/services/auth/cmd", "github.com/krewire/services/auth/internal"},
		"state":    {"github.com/krewire/services/auth/middleware", "github.com/krewire/services/auth/webauth", "github.com/krewire/services/auth/cmd", "github.com/krewire/services/auth/internal"},
		// delegation sits above identity, rbac and audit, below transports.
		"delegation": {"github.com/krewire/services/auth/middleware", "github.com/krewire/services/auth/webauth", "github.com/krewire/services/auth/cmd", "github.com/krewire/services/auth/internal"},
	}

	domains := []string{"identity", "rbac", "audit", "state", "delegation", "sso", "webauth", "middleware"}
	for _, domain := range domains {
		dirPath := filepath.Join(root, domain)
		if _, statErr := os.Stat(dirPath); statErr != nil {
			continue
		}
		err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}

			if strings.HasSuffix(path, "_test.go") {
				return nil
			}

			rel, _ := filepath.Rel(root, path)
			parts := strings.Split(rel, string(os.PathSeparator))
			if len(parts) < 1 {
				return nil
			}
			subsystem := parts[0]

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
			t.Fatalf("failed walking %s directory: %v", domain, err)
		}
	}
}
