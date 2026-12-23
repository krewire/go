// Package archcheck validates Go package import graphs against Krewire's
// layer-aware dependency policy and narrow official-driver exception rules.
package archcheck

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Violation describes a single dependency policy violation.
type Violation struct {
	Rule     string
	Importer string
	Imported string
	File     string
	IsTest   bool
	Message  string
}

func (v Violation) String() string {
	return fmt.Sprintf("[%s] %s -> %s (%s): %s", v.Rule, v.Importer, v.Imported, v.File, v.Message)
}

// Contract defines the architectural layers, official-driver exceptions, and
// peer isolation rules enforced by Scan.
type Contract struct {
	ModulePrefix      string
	Layers            map[string]int
	AllowedDrivers    map[string]string
	AllowedThirdParty map[string]bool
	ForbiddenPeers    []string
}

// DefaultContract returns the canonical Krewire Go Libraries contract.
func DefaultContract() Contract {
	return Contract{
		ModulePrefix: "pkg.krewire.com/go/",
		Layers: map[string]int{
			"core":          1,
			"ai":            2,
			"api":           2,
			"async":         2,
			"cloud":         2,
			"data":          2,
			"mcp":           2,
			"messaging":     2,
			"observability": 2,
			"runtime":       2,
			"security":      2,
			"testing":       2,
			"tui":           2,
			"ui":            2,
			"web":           2,
			"app":           3,
			"devtools":      3,
		},
		AllowedDrivers: map[string]string{
			"github.com/go-sql-driver/mysql": "pkg.krewire.com/go/data/mysql",
			"github.com/jackc/pgx/v5/stdlib": "pkg.krewire.com/go/data/postgres",
			"modernc.org/sqlite":             "pkg.krewire.com/go/data/sqlite",
		},
		AllowedThirdParty: map[string]bool{},
		ForbiddenPeers: []string{
			"github.com/krewire/krew",
			"github.com/krewire/auth",
			"github.com/krewire/cloud",
			"github.com/krewire/dash",
			"github.com/krewire/course",
			"github.com/krewire/krewire.com",
			"github.com/krewire/krewire.github.io",
		},
	}
}

type pkgEdge struct {
	to     string
	file   string
	isTest bool
}

// Scan inspects all Go files in governed modules under root and returns every
// dependency violation found under contract.
func Scan(root string, contract Contract) ([]Violation, error) {
	var violations []Violation
	edges := make(map[string][]pkgEdge)
	fset := token.NewFileSet()

	modules := make([]string, 0, len(contract.Layers))
	for mod := range contract.Layers {
		modules = append(modules, mod)
	}
	sort.Strings(modules)

	for _, mod := range modules {
		modDir := filepath.Join(root, mod)
		if _, err := os.Stat(modDir); errors.Is(err, os.ErrNotExist) {
			continue
		}
		fromLayer := contract.Layers[mod]
		err := filepath.WalkDir(modDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "vendor" || name == "testdata" || strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}

			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			pkgDir := filepath.ToSlash(filepath.Dir(rel))
			fromPkg := contract.ModulePrefix + pkgDir
			isTest := strings.HasSuffix(path, "_test.go")

			fileAST, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return fmt.Errorf("parse %s: %w", relSlash, err)
			}

			for _, impSpec := range fileAST.Imports {
				imp, err := strconv.Unquote(impSpec.Path.Value)
				if err != nil {
					continue
				}
				if isStdlibImport(imp) {
					continue
				}
				if v, handled := checkImport(fromPkg, fromLayer, imp, relSlash, isTest, contract); handled {
					if v != nil {
						violations = append(violations, *v)
					}
					continue
				}
				if strings.HasPrefix(imp, contract.ModulePrefix) {
					edges[fromPkg] = append(edges[fromPkg], pkgEdge{to: imp, file: relSlash, isTest: isTest})
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	violations = append(violations, detectCycles(edges)...)
	sort.Slice(violations, func(i, j int) bool {
		if violations[i].Rule != violations[j].Rule {
			return violations[i].Rule < violations[j].Rule
		}
		if violations[i].Importer != violations[j].Importer {
			return violations[i].Importer < violations[j].Importer
		}
		return violations[i].Imported < violations[j].Imported
	})
	return violations, nil
}

func isStdlibImport(imp string) bool {
	first, _, _ := strings.Cut(imp, "/")
	return !strings.Contains(first, ".")
}

func checkImport(fromPkg string, fromLayer int, imp, file string, isTest bool, c Contract) (*Violation, bool) {
	for _, peer := range c.ForbiddenPeers {
		if imp == peer || strings.HasPrefix(imp, peer+"/") {
			return &Violation{
				Rule:     "ARCH-L002",
				Importer: fromPkg,
				Imported: imp,
				File:     file,
				IsTest:   isTest,
				Message:  "forbidden product/platform peer import",
			}, true
		}
	}

	if rest, ok := strings.CutPrefix(imp, c.ModulePrefix); ok {
		toMod, _, _ := strings.Cut(rest, "/")
		toLayer, known := c.Layers[toMod]
		if !known {
			return nil, false
		}
		if fromLayer < toLayer {
			return &Violation{
				Rule:     "ARCH-L001",
				Importer: fromPkg,
				Imported: imp,
				File:     file,
				IsTest:   isTest,
				Message:  fmt.Sprintf("upward import from layer %d to layer %d", fromLayer, toLayer),
			}, true
		}
		return nil, false
	}

	if adapterPkg, isDriver := c.AllowedDrivers[imp]; isDriver {
		if fromPkg == adapterPkg {
			return nil, true
		}
		return &Violation{
			Rule:     "ARCH-P001",
			Importer: fromPkg,
			Imported: imp,
			File:     file,
			IsTest:   isTest,
			Message:  fmt.Sprintf("official driver %q may only be imported by adapter package %s", imp, adapterPkg),
		}, true
	}

	if c.AllowedThirdParty[imp] {
		return nil, true
	}

	return &Violation{
		Rule:     "ARCH-P001",
		Importer: fromPkg,
		Imported: imp,
		File:     file,
		IsTest:   isTest,
		Message:  "unapproved third-party import in governed Krewire Library",
	}, true
}

func detectCycles(edges map[string][]pkgEdge) []Violation {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int)
	var stack []string
	var edgeStack []pkgEdge
	seen := make(map[string]bool)
	var violations []Violation

	nodes := make([]string, 0, len(edges))
	for k := range edges {
		nodes = append(nodes, k)
	}
	sort.Strings(nodes)

	var dfs func(u string)
	dfs = func(u string) {
		state[u] = visiting
		stack = append(stack, u)
		for _, e := range edges[u] {
			if e.to == u {
				continue
			}
			switch state[e.to] {
			case unvisited:
				edgeStack = append(edgeStack, e)
				dfs(e.to)
				edgeStack = edgeStack[:len(edgeStack)-1]
			case visiting:
				idx := -1
				for i := len(stack) - 1; i >= 0; i-- {
					if stack[i] == e.to {
						idx = i
						break
					}
				}
				if idx == -1 {
					continue
				}
				hasTest := e.isTest
				for i := idx; i < len(edgeStack); i++ {
					if edgeStack[i].isTest {
						hasTest = true
						break
					}
				}
				rule := "ARCH-L003"
				msg := "circular dependency in production imports"
				if hasTest {
					rule = "ARCH-L006"
					msg = "circular dependency closed via test import"
				}
				key := rule + ":" + u + "->" + e.to
				if !seen[key] {
					seen[key] = true
					violations = append(violations, Violation{
						Rule:     rule,
						Importer: u,
						Imported: e.to,
						File:     e.file,
						IsTest:   hasTest,
						Message:  msg,
					})
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[u] = visited
	}

	for _, n := range nodes {
		if state[n] == unvisited {
			dfs(n)
		}
	}
	return violations
}
