package authz

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// TestImportBoundary keeps authz pure Go standard library plus the two
// first-party packages it builds on (auth for identity, model for evidence),
// so every surface can share it without pulling in third-party code.
func TestImportBoundary(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"github.com/krewire/krewire/auth": true, "github.com/krewire/krewire/model": true}
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			for _, imp := range f.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				first, _, _ := strings.Cut(path, "/")
				if strings.Contains(first, ".") && !allowed[path] && !strings.HasSuffix(name, "_test.go") {
					t.Errorf("%s imports %q: authz may import only the standard library, auth and model", name, path)
				}
			}
		}
	}
}
