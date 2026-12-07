package cloud_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestLayering verifies downward-only dependencies across cloud monorepo subsystems.
func TestLayering(t *testing.T) {
	root := repoDir(t)
	fset := token.NewFileSet()

	// Leaf/core subsystems must never import high-level orchestrators like pkg/api, cmd, or internal app
	bannedInLeaf := map[string][]string{
		"controlplane": {"github.com/krewire/services/cloud/api", "github.com/krewire/services/cloud/cmd", "github.com/krewire/services/cloud/internal", "github.com/krewire/services/cloud/agentruntime"},
		"runner":       {"github.com/krewire/services/cloud/api", "github.com/krewire/services/cloud/cmd", "github.com/krewire/services/cloud/internal"},
		"supervisor":   {"github.com/krewire/services/cloud/api", "github.com/krewire/services/cloud/cmd", "github.com/krewire/services/cloud/internal"},
		"gateway":      {"github.com/krewire/services/cloud/api", "github.com/krewire/services/cloud/cmd", "github.com/krewire/services/cloud/internal"},
		"billing":      {"github.com/krewire/services/cloud/api", "github.com/krewire/services/cloud/cmd", "github.com/krewire/services/cloud/internal"},
		"agentruntime": {"github.com/krewire/services/cloud/api", "github.com/krewire/services/cloud/cmd", "github.com/krewire/services/cloud/internal"},
	}

	for _, scanDir := range []string{"agentruntime", "controlplane", "gateway", "runner", "supervisor", "billing", "compliance", "mtls", "secrets"} {
		dirPath := filepath.Join(root, scanDir)
		if _, statErr := os.Stat(dirPath); statErr != nil {
			continue
		}
		err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}

			// Skip test files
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
			t.Fatalf("failed walking %s directory: %v", scanDir, err)
		}
	}
}
