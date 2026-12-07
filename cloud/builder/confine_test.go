package builder

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckSourceConfinement(t *testing.T) {
	base := t.TempDir()
	sibling := filepath.Join(base, "tenant-b", "app")
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	newTree := func(t *testing.T, files map[string]string) string {
		dir, err := os.MkdirTemp(base, "src")
		if err != nil {
			t.Fatal(err)
		}
		for name, content := range files {
			p := filepath.Join(dir, name)
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}

	ok := newTree(t, map[string]string{
		"go.mod":         "module app\n\ngo 1.27.1\n\nreplace example.com/lib => ./lib\nreplace (\n\texample.com/x v1.0.0 => example.com/y v1.2.0 // module path, not a directory\n)\n",
		"main.go":        "package main\nfunc main(){}\n",
		"lib/go.mod":     "module example.com/lib\n",
		".krewire/x/bin": "build output",
	})
	if err := os.Symlink("main.go", filepath.Join(ok, "alias.go")); err != nil {
		t.Fatal(err)
	}
	if err := CheckSourceConfinement(ok); err != nil {
		t.Fatalf("confined tree rejected: %v", err)
	}

	cases := map[string]func(dir string){
		"symlink to host file": func(dir string) { _ = os.Symlink("/etc/passwd", filepath.Join(dir, "leak.go")) },
		"symlink to sibling":   func(dir string) { _ = os.Symlink(sibling, filepath.Join(dir, "vendor")) },
		"replace to sibling": func(dir string) {
			_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module app\nreplace example.com/b => ../tenant-b/app\n"), 0o644)
		},
		"replace block absolute": func(dir string) {
			_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module app\nreplace (\n\texample.com/b => "+sibling+"\n)\n"), 0o644)
		},
		"go.work": func(dir string) {
			_ = os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.27.1\nuse ../tenant-b/app\n"), 0o644)
		},
	}
	for name, mutate := range cases {
		dir := newTree(t, map[string]string{"go.mod": "module app\n", "main.go": "package main\n"})
		mutate(dir)
		if err := CheckSourceConfinement(dir); !errors.Is(err, ErrSourceEscapesRoot) {
			t.Errorf("%s: err = %v, want ErrSourceEscapesRoot", name, err)
		}
	}
}
