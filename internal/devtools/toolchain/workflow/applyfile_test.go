package workflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/internal/devtools/toolchain/contract"
	"pkg.krewire.com/go/security/http"
)

// TestApplyFileIsConfined plants a symlink after authorization would have
// run and proves that applyFile still cannot read, overwrite, or delete the
// outside sentinel, and that its errors carry no host path (#163).
func TestApplyFileIsConfined(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, outside := filepath.Join(base, "repo"), filepath.Join(base, "outside")
	for _, d := range []string{root, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("SENTINEL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	for _, call := range []contract.ToolCall{
		{Tool: contract.ToolWriteFile, Path: "link/sentinel", Content: "PWNED"},
		{Tool: contract.ToolWriteFile, Path: "link/new", Content: "PWNED"},
		{Tool: contract.ToolDeleteFile, Path: "link/sentinel"},
		{Tool: contract.ToolWriteFile, Path: "../outside/sentinel", Content: "PWNED"},
	} {
		_, err := applyFile(root, call)
		if !errors.Is(err, sec.ErrPathTraversal) {
			t.Errorf("%s %s: want ErrPathTraversal, got %v", call.Tool, call.Path, err)
		}
		if err != nil && strings.Contains(err.Error(), base) {
			t.Errorf("error discloses host path: %v", err)
		}
	}
	if data, _ := os.ReadFile(sentinel); string(data) != "SENTINEL" {
		t.Fatalf("sentinel changed: %q", data)
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Fatal("file created outside the workspace")
	}

	m, err := applyFile(root, contract.ToolCall{Tool: contract.ToolWriteFile, Path: "pkg/a.txt", Content: "a\nb\n"})
	if err != nil || m.Action != "created" || m.LinesAdded != 2 {
		t.Fatalf("confined write: %+v %v", m, err)
	}
	m, err = applyFile(root, contract.ToolCall{Tool: contract.ToolDeleteFile, Path: "pkg/a.txt"})
	if err != nil || m.Action != "deleted" || m.LinesRemoved != 2 {
		t.Fatalf("confined delete: %+v %v", m, err)
	}
}
