package docscheck

import (
	"bufio"
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// WorkUses parses the "use" directives of a go.work file and returns the
// cleaned, sorted directories.
func WorkUses(work []byte) ([]string, error) {
	var uses []string
	inBlock := false
	sc := bufio.NewScanner(bytes.NewReader(work))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "":
		case inBlock && line == ")":
			inBlock = false
		case inBlock:
			uses = append(uses, path.Clean(strings.Trim(line, `"`)))
		case line == "use (":
			inBlock = true
		case strings.HasPrefix(line, "use "):
			uses = append(uses, path.Clean(strings.Trim(strings.TrimSpace(line[4:]), `"`)))
		}
	}
	if inBlock {
		return nil, errors.New("go.work: unterminated use block")
	}
	sort.Strings(uses)
	return uses, sc.Err()
}

// Workspace is the module layout declared by go.work.
type Workspace struct {
	Core     []string // in-repository module directories, e.g. "orm"
	Siblings []string // members outside the repository, e.g. "../hub/mysql"
}

// LoadWorkspace reads root/go.work.
func LoadWorkspace(root string) (Workspace, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		return Workspace{}, err
	}
	uses, err := WorkUses(data)
	if err != nil {
		return Workspace{}, err
	}
	var ws Workspace
	for _, u := range uses {
		if strings.HasPrefix(u, "../") {
			ws.Siblings = append(ws.Siblings, u)
		} else {
			ws.Core = append(ws.Core, u)
		}
	}
	return ws, nil
}

// ModulePath returns the module directive of dir/go.mod.
func ModulePath(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "module" {
			return strings.Trim(f[1], `"`), nil
		}
	}
	return "", errors.New(dir + "/go.mod: no module directive")
}

// Packages returns the slash-separated directories under modDir (relative to
// it, "." for the root) that contain non-test Go files, excluding testdata,
// hidden directories, and nested modules.
func Packages(modDir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(modDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if p != modDir {
			if name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir
			}
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return err
		}
		for _, e := range entries {
			n := e.Name()
			if !e.IsDir() && strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
				rel, _ := filepath.Rel(modDir, p)
				out = append(out, filepath.ToSlash(rel))
				break
			}
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// StringConsts returns the string constants of the given type declared in a
// Go source file, in declaration order.
func StringConsts(file, typeName string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			id, ok := vs.Type.(*ast.Ident)
			if !ok || id.Name != typeName {
				continue
			}
			for _, v := range vs.Values {
				if lit, ok := v.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						return nil, err
					}
					out = append(out, s)
				}
			}
		}
	}
	return out, nil
}
