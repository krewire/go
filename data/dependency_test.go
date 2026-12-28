package data_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestDataDependencies asserts that pkg.krewire.com/go/data adheres strictly to
// the downward-only dependency rule. It may only depend on standard library
// packages, core/errors, core/model, and its own non-DB persistence helpers
// (data/file, data/fs, data/storage).
func TestDataDependencies(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse dir: %v", err)
	}

	allowed := map[string]bool{
		"core/errors":  true,
		"core/model":   true,
		"data/file":    true,
		"data/fs":      true,
		"data/storage": true,
	}

	for pkgName, pkg := range pkgs {
		for filename, file := range pkg.Files {
			for _, imp := range file.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatalf("unquote %s: %v", imp.Path.Value, err)
				}

				if strings.HasPrefix(path, "pkg.krewire.com/go/") {
					sub := strings.TrimPrefix(path, "pkg.krewire.com/go/")
					if !allowed[sub] {
						t.Errorf("%s (%s): illegal upward dependency on %s",
							filepath.Base(filename), pkgName, path)
					}
				}
			}
		}
	}
}
