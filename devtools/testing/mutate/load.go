// Package mutate implements AST mutation testing for Go packages using only
// the standard library (krewire/krewire#177-#181).
//
// Pipeline: Load type-checks the package from source against compiler export
// data; Generate walks go/ast and emits typed arithmetic, relational and
// boolean mutants as byte-range rewrites; Prune drops mutants that are
// provably equivalent or subsumed; Run evaluates the rest in parallel with
// `go test -overlay`, so the source tree is never modified, and computes the
// kill score. See docs/foundation/phase2/architecture.md.
package mutate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"path/filepath"
	"time"

	"pkg.krewire.com/go/devtools/testing/gotest"
)

// Package is a parsed and type-checked package ready for mutation.
type Package struct {
	ImportPath string
	Dir        string
	Fset       *token.FileSet
	Files      []*File
	Info       *types.Info
	TypeErrors []error // non-fatal: generation degrades to untyped checks
}

// File is one non-test source file of the package.
type File struct {
	Path string // absolute
	Name string // base name
	Src  []byte
	AST  *ast.File
}

type listedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	Export     string
	ImportMap  map[string]string
	DepOnly    bool
	Error      *struct{ Err string }
}

// Load lists dir with `go list -export -deps -json`, parses the target
// package's non-test files and type-checks them against the dependencies'
// export data. Errors from the type checker are recorded, not fatal.
func Load(ctx context.Context, exec gotest.Executor, dir string) (*Package, error) {
	if exec == nil {
		exec = gotest.Local{}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	res := exec.Run(ctx, gotest.Command{
		Dir:     abs,
		Args:    []string{"go", "list", "-export", "-deps", "-json", "."},
		Timeout: 5 * time.Minute,
	})
	if res.Err != nil || res.ExitCode != 0 {
		return nil, fmt.Errorf("mutate: go list failed (exit %d, %v): %s", res.ExitCode, res.Err, tail(res.Output))
	}
	exports := map[string]string{}
	var target *listedPackage
	dec := json.NewDecoder(bytes.NewReader(res.Output))
	for {
		var lp listedPackage
		if err := dec.Decode(&lp); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("mutate: decode go list output: %w", err)
		}
		if lp.Export != "" {
			exports[lp.ImportPath] = lp.Export
		}
		if !lp.DepOnly {
			p := lp
			target = &p
		}
	}
	if target == nil {
		return nil, errors.New("mutate: go list returned no target package")
	}
	if target.Error != nil {
		return nil, fmt.Errorf("mutate: %s", target.Error.Err)
	}
	pkg := &Package{ImportPath: target.ImportPath, Dir: target.Dir, Fset: token.NewFileSet()}
	var files []*ast.File
	for _, name := range target.GoFiles {
		path := filepath.Join(target.Dir, name)
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		f, err := parser.ParseFile(pkg.Fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		pkg.Files = append(pkg.Files, &File{Path: path, Name: name, Src: src, AST: f})
		files = append(files, f)
	}
	lookup := func(path string) (io.ReadCloser, error) {
		if mapped, ok := target.ImportMap[path]; ok {
			path = mapped
		}
		exp, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("mutate: no export data for %q", path)
		}
		return os.Open(exp)
	}
	pkg.Info = &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Uses:  map[*ast.Ident]types.Object{},
	}
	conf := types.Config{
		Importer: importer.ForCompiler(pkg.Fset, "gc", lookup),
		Error:    func(err error) { pkg.TypeErrors = append(pkg.TypeErrors, err) },
	}
	_, _ = conf.Check(target.ImportPath, pkg.Fset, files, pkg.Info)
	return pkg, nil
}

func tail(b []byte) string {
	const max = 2048
	if len(b) > max {
		b = b[len(b)-max:]
	}
	return string(b)
}
