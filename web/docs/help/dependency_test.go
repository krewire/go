package help_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestDependencies keeps book and book/help downward-only: no web or web/ssg,
// and help adds no third-party imports (only stdlib, book and markdown).
func TestDependencies(t *testing.T) {
	allowedHelp := map[string]bool{"go.krewire.com/web/docs": true, "go.krewire.com/web/markdown": true}
	for _, dir := range []string{".", ".."} {
		fset := token.NewFileSet()
		pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
			return !strings.HasSuffix(fi.Name(), "_test.go")
		}, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, pkg := range pkgs {
			for name, f := range pkg.Files {
				for _, imp := range f.Imports {
					p, _ := strconv.Unquote(imp.Path.Value)
					if p == "go.krewire.com/web/server" || strings.HasPrefix(p, "go.krewire.com/web/server/") {
						t.Errorf("%s imports %s", filepath.Join(dir, filepath.Base(name)), p)
					}
					if dir == "." && strings.Contains(strings.SplitN(p, "/", 2)[0], ".") && !allowedHelp[p] {
						t.Errorf("help/%s imports non-stdlib %s", filepath.Base(name), p)
					}
				}
			}
		}
	}
}
