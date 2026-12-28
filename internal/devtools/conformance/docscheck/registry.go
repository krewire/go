package docscheck

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// RegistryFile is the recorded krew command registry the CLI reference is
// checked against. It is regenerated from a krew checkout by
// `go run ./cmd/krewregistry -krew ../../../../krew` from internal/devtools/conformance (see the docs CI job).
const RegistryFile = "docs/tools/krew/registry.json"

// Registry is a machine-readable snapshot of the krew command registry.
type Registry struct {
	Schema   string            `json:"schema"`
	Source   string            `json:"source"` // file the commands were read from
	Commands []RegistryCommand `json:"commands"`
}

// RegistryCommand is one top-level krew command.
type RegistryCommand struct {
	Name   string   `json:"name"`
	Group  string   `json:"group"`
	Core   bool     `json:"core,omitempty"`
	Hidden bool     `json:"hidden,omitempty"`
	Flags  []string `json:"flags"`
}

// RegistrySchema identifies the registry.json format.
const RegistrySchema = "krewire.krew-registry/v1"

// LoadRegistry reads RegistryFile under root.
func LoadRegistry(root string) (Registry, error) {
	var r Registry
	data, err := os.ReadFile(filepath.Join(root, RegistryFile))
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(data, &r)
	return r, err
}

// Command returns the named command.
func (r Registry) Command(name string) (RegistryCommand, bool) {
	for _, c := range r.Commands {
		if c.Name == name {
			return c, true
		}
	}
	return RegistryCommand{}, false
}

// flagMethods maps flag.FlagSet methods to the index of their name argument.
var flagMethods = map[string]int{
	"Bool": 0, "String": 0, "Int": 0, "Int64": 0, "Uint": 0, "Uint64": 0, "Float64": 0, "Duration": 0,
	"Func": 0, "BoolFunc": 0,
	"BoolVar": 1, "StringVar": 1, "IntVar": 1, "Int64Var": 1, "UintVar": 1, "Uint64Var": 1,
	"Float64Var": 1, "DurationVar": 1, "Var": 1, "TextVar": 1,
}

type goPkg struct {
	name   string
	funcs  map[string]*ast.FuncDecl
	consts map[string]string
}

func parseDir(dir string) (*goPkg, error) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	p := &goPkg{funcs: map[string]*ast.FuncDecl{}, consts: map[string]string{}}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, 0)
		if err != nil {
			return nil, err
		}
		p.name = f.Name.Name
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					p.funcs[d.Name.Name] = d
				}
			case *ast.GenDecl:
				if d.Tok != token.CONST {
					continue
				}
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					for i, id := range vs.Names {
						if i < len(vs.Values) {
							if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
								p.consts[id.Name], _ = strconv.Unquote(lit.Value)
							}
						}
					}
				}
			}
		}
	}
	return p, nil
}

// ExtractRegistry reads the krew command registry from a krew checkout:
// commands from core/cli/app.go (tui.NewCommand chains) and flags from the
// register functions in core/cli and core/commands.
func ExtractRegistry(krewDir string) (Registry, error) {
	cliDir := filepath.Join(krewDir, "core", "cli")
	pkgs := map[string]*goPkg{}
	for _, d := range []string{cliDir, filepath.Join(krewDir, "core", "commands")} {
		p, err := parseDir(d)
		if err != nil {
			return Registry{}, err
		}
		pkgs[p.name] = p
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(cliDir, "app.go"), nil, 0)
	if err != nil {
		return Registry{}, err
	}
	local := f.Name.Name
	reg := Registry{Schema: RegistrySchema, Source: "github.com/krewire/krew/core/cli/app.go"}
	byCall := map[*ast.CallExpr]*RegistryCommand{}
	var order []*ast.CallExpr
	var walkErr error

	// base finds the tui.NewCommand call at the root of a With* chain.
	var base func(e ast.Expr) *ast.CallExpr
	base = func(e ast.Expr) *ast.CallExpr {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			return nil
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return nil
		}
		if sel.Sel.Name == "NewCommand" {
			return call
		}
		return base(sel.X)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name == "NewCommand" && len(call.Args) == 4 {
			if _, seen := byCall[call]; !seen {
				name, err := stringArg(call.Args[0], local, pkgs)
				if err != nil {
					walkErr = err
					return false
				}
				cmd := &RegistryCommand{Name: name}
				flags, err := registerFlags(call.Args[2], local, pkgs)
				if err != nil {
					walkErr = fmt.Errorf("command %s: %w", name, err)
					return false
				}
				cmd.Flags = flags
				byCall[call] = cmd
				order = append(order, call)
			}
			return true
		}
		b := base(sel.X)
		if b == nil {
			return true
		}
		if _, seen := byCall[b]; !seen {
			return true // NewCommand visited after its chain; handled below
		}
		applyModifier(byCall[b], sel.Sel.Name, call.Args)
		return true
	})
	if walkErr != nil {
		return reg, walkErr
	}
	// Modifiers are visited before the inner NewCommand call; apply them now.
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name != "NewCommand" {
			if b := base(sel.X); b != nil && byCall[b] != nil {
				applyModifier(byCall[b], sel.Sel.Name, call.Args)
			}
		}
		return true
	})
	for _, c := range order {
		reg.Commands = append(reg.Commands, *byCall[c])
	}
	sort.Slice(reg.Commands, func(i, j int) bool { return reg.Commands[i].Name < reg.Commands[j].Name })
	if len(reg.Commands) == 0 {
		return reg, fmt.Errorf("no tui.NewCommand registrations found in %s", filepath.Join(cliDir, "app.go"))
	}
	return reg, nil
}

func applyModifier(c *RegistryCommand, method string, args []ast.Expr) {
	switch method {
	case "WithGroup":
		if len(args) == 1 {
			if lit, ok := args[0].(*ast.BasicLit); ok {
				c.Group, _ = strconv.Unquote(lit.Value)
			}
		}
	case "WithCore":
		c.Core = true
	case "WithHidden":
		if len(args) == 1 {
			if id, ok := args[0].(*ast.Ident); ok {
				c.Hidden = id.Name == "true"
			}
		}
	}
}

func stringArg(e ast.Expr, pkg string, pkgs map[string]*goPkg) (string, error) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			return strconv.Unquote(e.Value)
		}
	case *ast.Ident:
		if p := pkgs[pkg]; p != nil {
			if v, ok := p.consts[e.Name]; ok {
				return v, nil
			}
		}
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			if p := pkgs[id.Name]; p != nil {
				if v, ok := p.consts[e.Sel.Name]; ok {
					return v, nil
				}
			}
		}
	}
	return "", fmt.Errorf("non-constant string argument %T", e)
}

// registerFlags resolves a register function reference and returns the
// sorted flag names it (and same-package helpers it passes the FlagSet to)
// defines.
func registerFlags(e ast.Expr, local string, pkgs map[string]*goPkg) ([]string, error) {
	var pkg, name string
	switch e := e.(type) {
	case *ast.Ident:
		if e.Name == "nil" {
			return []string{}, nil
		}
		pkg, name = local, e.Name
	case *ast.SelectorExpr:
		id, ok := e.X.(*ast.Ident)
		if !ok {
			return nil, fmt.Errorf("unsupported register expression")
		}
		pkg, name = id.Name, e.Sel.Name
	default:
		return nil, fmt.Errorf("unsupported register expression %T", e)
	}
	set := map[string]bool{}
	if err := collectFlags(pkgs, pkg, name, set, map[string]bool{}); err != nil {
		return nil, err
	}
	out := []string{}
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out, nil
}

func collectFlags(pkgs map[string]*goPkg, pkg, name string, set, visiting map[string]bool) error {
	key := pkg + "." + name
	if visiting[key] {
		return nil
	}
	visiting[key] = true
	p := pkgs[pkg]
	if p == nil {
		return fmt.Errorf("package %s not parsed", pkg)
	}
	fn := p.funcs[name]
	if fn == nil {
		return fmt.Errorf("function %s not found", key)
	}
	params := fn.Type.Params.List
	if len(params) == 0 || len(params[0].Names) == 0 {
		return nil
	}
	fs := params[0].Names[0].Name
	var err error
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || err != nil {
			return err == nil
		}
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			if id, ok := fun.X.(*ast.Ident); ok && id.Name == fs {
				if idx, ok := flagMethods[fun.Sel.Name]; ok && idx < len(call.Args) {
					var v string
					if v, err = stringArg(call.Args[idx], pkg, pkgs); err == nil {
						set[v] = true
					}
				}
			} else if ok && pkgs[id.Name] != nil && passesFlagSet(call, fs) {
				err = collectFlags(pkgs, id.Name, fun.Sel.Name, set, visiting)
			}
		case *ast.Ident:
			if passesFlagSet(call, fs) && p.funcs[fun.Name] != nil {
				err = collectFlags(pkgs, pkg, fun.Name, set, visiting)
			}
		}
		return true
	})
	return err
}

func passesFlagSet(call *ast.CallExpr, fs string) bool {
	for _, a := range call.Args {
		if id, ok := a.(*ast.Ident); ok && id.Name == fs {
			return true
		}
	}
	return false
}
