package whatsapp_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestDependencies keeps the channel packages standard-library only, plus
// the commerce root: no third-party, cloud or auth imports.
func TestDependencies(t *testing.T) {
	for _, dir := range []string{".", "cloudapi", "whatsapptest"} {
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
					first := strings.Split(p, "/")[0]
					switch {
					case !strings.Contains(first, "."):
					case p == "github.com/krewire/krewire/commerce",
						p == "github.com/krewire/krewire/commerce/whatsapp":
					default:
						t.Errorf("%s imports %s: only the standard library and commerce are allowed",
							filepath.Join(dir, filepath.Base(name)), p)
					}
				}
			}
		}
	}
}
