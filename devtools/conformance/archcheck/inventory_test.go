package archcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func inventoryRepo(t *testing.T, work string, mods map[string]string) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), work)
	for dir, path := range mods {
		writeFile(t, filepath.Join(root, dir, "go.mod"), "module "+path+"\n\ngo 1.27\n")
	}
	return root
}

func TestCheckInventory(t *testing.T) {
	c := fixture(t)
	good := map[string]string{"base": "example.com/core/base", "mid": "example.com/core/mid",
		"lib1": "example.com/core/lib1", "lib2": "example.com/core/lib2"}
	work := "go 1.27\n\nuse (\n\t./base\n\t./mid\n\t./lib1\n\t./lib2 // comment\n\t../sibling\n)\n"

	root := inventoryRepo(t, work, good)
	if fs, err := c.CheckInventory(root); err != nil || len(fs) != 0 {
		t.Fatalf("clean inventory flagged: %v %v", fs, err)
	}

	cases := map[string]func() string{
		"module missing from contract": func() string {
			m := map[string]string{"extra": "example.com/core/extra"}
			for k, v := range good {
				m[k] = v
			}
			return inventoryRepo(t, strings.Replace(work, "./lib2", "./lib2\n\t./extra", 1), m)
		},
		"unit missing from go.work": func() string {
			return inventoryRepo(t, strings.Replace(work, "\t./mid\n", "", 1), good)
		},
		"module path mismatch": func() string {
			m := map[string]string{}
			for k, v := range good {
				m[k] = v
			}
			m["lib1"] = "example.com/core/renamed"
			return inventoryRepo(t, work, m)
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			fs, err := c.CheckInventory(mk())
			if err != nil || len(fs) == 0 || fs[0].Rule != RuleInventory {
				t.Fatalf("not caught: %v %v", fs, err)
			}
		})
	}
}

func TestSyncBlock(t *testing.T) {
	doc := "a\n<!-- archcontract:x:begin -->\nold\n<!-- archcontract:x:end -->\nb"
	got, ok := SyncBlock(doc, "x", "new\n")
	if !ok || got != "a\n<!-- archcontract:x:begin -->\nnew\n<!-- archcontract:x:end -->\nb" {
		t.Fatalf("got %q", got)
	}
	if _, ok := SyncBlock("none", "x", ""); ok {
		t.Fatal("missing markers reported present")
	}
}
