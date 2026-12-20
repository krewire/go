package marketing_test

import (
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestMarketingDependencies keeps the package on the standard library and the
// mail package only, so the mail module stays downward-only.
func TestMarketingDependencies(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				first, _, _ := strings.Cut(p, "/")
				if strings.Contains(first, ".") && p != "pkg.krewire.com/go/messaging/mail" {
					t.Errorf("%s imports %s: marketing may import only the standard library and mail", name, p)
				}
			}
		}
	}
}
