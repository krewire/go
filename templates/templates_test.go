package templates

import (
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNewRendersEveryStarter(t *testing.T) {
	if !slices.Contains(Names(), Store) || !slices.Contains(Names(), "bootstrap") {
		t.Fatalf("Names = %v", Names())
	}
	for _, name := range Names() {
		dir := filepath.Join(t.TempDir(), "my-shop")
		files, err := New(name, dir, Data{Name: "my-shop", Module: "example.com/my-shop"})
		if err != nil || !slices.Contains(files, "main.go") {
			t.Fatalf("%s: %v %v", name, files, err)
		}
		for _, f := range files {
			body, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(body), "<%") || strings.HasSuffix(f, ".tmpl") {
				t.Errorf("%s: %s is not rendered", name, f)
			}
			if strings.HasSuffix(f, ".go") {
				if _, err := parser.ParseFile(token.NewFileSet(), f, body, parser.AllErrors); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			}
		}
		if name == Store {
			for _, want := range []string{".gitignore", ".env.example", "go.mod", "README.md", "internal/shop/seed/demo.json"} {
				if !slices.Contains(files, want) {
					t.Errorf("store starter misses %s", want)
				}
			}
		}
		if _, err := New(name, dir, Data{Name: "my-shop"}); !errors.Is(err, ErrNotEmpty) {
			t.Errorf("rendering over a project: %v", err)
		}
	}
}

func TestInvalidInput(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []Data{{}, {Name: "My Shop"}, {Name: "../up"}, {Name: "ok", Module: "a b"}, {Name: "ok", Module: "x/../y"}, {Name: "ok", Module: "x\"\ny"}} {
		if _, err := New(Store, dir, d); err == nil {
			t.Errorf("%+v was accepted", d)
		}
	}
	if _, err := New("nope", dir, Data{Name: "ok"}); err == nil || !strings.Contains(err.Error(), "bootstrap") {
		t.Errorf("unknown starter: %v", err)
	}
	if _, err := Render(fstest.MapFS{"x.tmpl": {Data: []byte("<% .Nope %>")}}, dir, Data{Name: "ok"}); err == nil {
		t.Error("an unknown placeholder was accepted")
	}
}
