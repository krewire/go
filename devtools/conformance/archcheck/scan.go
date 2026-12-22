package archcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// ReportSchema identifies the machine-readable report format.
const ReportSchema = "krewire.archcheck.report/v1"

// Exit codes of the analyzer command. They are stable for CI.
const (
	ExitClean     = 0 // no blocking finding
	ExitViolation = 1 // at least one blocking finding
	ExitError     = 2 // usage, contract, or I/O error
)

// Options configures Scan.
type Options struct {
	// CachePath enables incremental mode: per-file results are reused when a
	// file's size, mtime, or content hash is unchanged. A missing, corrupt,
	// or mismatched cache falls back to a full scan.
	CachePath string
	// EvalOptions are passed to Contract.Evaluate.
	Eval EvalOptions
}

// Report is the analyzer result.
type Report struct {
	Schema          string    `json:"schema"`
	ContractVersion string    `json:"contractVersion"`
	Mode            string    `json:"mode"` // "full" or "incremental"
	Fallback        string    `json:"fallback,omitempty"`
	Files           int       `json:"files"`
	Parsed          int       `json:"parsed"` // files parsed this run (== Files in full mode)
	Edges           int       `json:"edges"`
	Findings        []Finding `json:"findings"`
	Blocking        int       `json:"blocking"`
	Excepted        int       `json:"excepted"`
	Warnings        int       `json:"warnings"`
}

// ExitCode maps the report to the stable exit code.
func (r *Report) ExitCode() int {
	if r.Blocking > 0 {
		return ExitViolation
	}
	return ExitClean
}

type fileEntry struct {
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
	Hash  string `json:"hash"`
	Edges []Edge `json:"edges"`
}

type cacheFile struct {
	Schema   string               `json:"schema"`
	Contract string               `json:"contract"` // hash of the contract the cache was built with
	Files    map[string]fileEntry `json:"files"`
}

const cacheSchema = "krewire.archcheck.cache/v2" // v2: edges carry the importing package and go.mod requirements

// Scan analyzes every Go file of every core unit under root (all build tags,
// test and generated files included), evaluates the contract, checks the
// workspace inventory, and reports Go files outside workspace modules.
func (c *Contract) Scan(root string, opts Options) (*Report, error) {
	contractHash := c.hash()
	rep := &Report{Schema: ReportSchema, ContractVersion: c.Version, Mode: "full"}
	prev := map[string]fileEntry{}
	if opts.CachePath != "" {
		rep.Mode = "incremental"
		if cf, err := readCache(opts.CachePath); err != nil {
			rep.Fallback = err.Error()
		} else if cf.Contract != contractHash {
			rep.Fallback = "cache was built with a different contract"
		} else {
			prev = cf.Files
		}
	}
	next := map[string]fileEntry{}
	var g Graph
	var extra []Finding
	inv := c.Rule(RuleInventory)
	for _, u := range c.CoreUnits() {
		files, err := unitFiles(root, u.Dir)
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			extra = append(extra, Finding{Rule: RuleInventory, Severity: inv.Severity, Pos: Position{File: u.Dir},
				From: u.Path, Message: "unit has no Go files: the analyzer would check nothing", Remediation: inv.Remediation})
		}
		var literals func(string) bool // foundation-layer units: collect literals naming a unit
		if u.Layer == c.FoundationLayer() {
			literals = func(v string) bool { return c.Resolve(v) != nil || strings.HasPrefix(v, "github.com/krewire/") }
		}
		reqs, err := ReadRequires(root, u)
		if err != nil {
			return nil, err
		}
		g.Edges = append(g.Edges, reqs...)
		for _, rel := range files {
			e, parsed, err := scanFile(root, rel, u, literals, prev)
			if err != nil {
				return nil, err
			}
			if parsed {
				rep.Parsed++
			}
			next[rel] = e
			g.Edges = append(g.Edges, e.Edges...)
		}
	}
	rep.Files, rep.Edges = len(next), len(g.Edges)
	rep.Findings = c.Evaluate(&g, opts.Eval)
	invFindings, err := c.CheckInventory(root)
	if err != nil {
		return nil, err
	}
	orphans, err := c.orphans(root)
	if err != nil {
		return nil, err
	}
	rep.Findings = append(append(append(rep.Findings, extra...), invFindings...), orphans...)
	SortFindings(rep.Findings)
	for _, f := range rep.Findings {
		switch f.Severity {
		case "error":
			rep.Blocking++
		case "excepted":
			rep.Excepted++
		default:
			rep.Warnings++
		}
	}
	if opts.CachePath != "" {
		if err := writeCache(opts.CachePath, cacheFile{Schema: cacheSchema, Contract: contractHash, Files: next}); err != nil {
			return nil, err
		}
	}
	return rep, nil
}

// Edges returns the import, literal, and go.mod edges of every core unit
// under root without evaluating them (full parse, no cache). Tools such as
// the dependency inventory use it to share the analyzer's view of the graph.
func (c *Contract) Edges(root string) (*Graph, error) {
	var g Graph
	for _, u := range c.CoreUnits() {
		files, err := unitFiles(root, u.Dir)
		if err != nil {
			return nil, err
		}
		reqs, err := ReadRequires(root, u)
		if err != nil {
			return nil, err
		}
		g.Edges = append(g.Edges, reqs...)
		for _, rel := range files {
			e, _, err := scanFile(root, rel, u, nil, nil)
			if err != nil {
				return nil, err
			}
			g.Edges = append(g.Edges, e.Edges...)
		}
	}
	return &g, nil
}

func (c *Contract) hash() string {
	b, _ := json.Marshal(c)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// skipDir reports directories that are never part of a unit's source.
func skipDir(name string) bool {
	return name == "testdata" || name == "vendor" || name == "node_modules" ||
		strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// unitFiles lists the unit's .go files (slash-separated, repository-relative),
// stopping at nested modules.
func unitFiles(root, dir string) ([]string, error) {
	base := filepath.Join(root, filepath.FromSlash(dir))
	var out []string
	err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != base {
				if skipDir(d.Name()) {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func scanFile(root, rel string, u Unit, literals func(string) bool, prev map[string]fileEntry) (fileEntry, bool, error) {
	unit := u.Path
	abs := filepath.Join(root, filepath.FromSlash(rel))
	fi, err := os.Stat(abs)
	if err != nil {
		return fileEntry{}, false, err
	}
	if p, ok := prev[rel]; ok && p.Size == fi.Size() && p.MTime == fi.ModTime().UnixNano() {
		return p, false, nil
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return fileEntry{}, false, err
	}
	sum := sha256.Sum256(data)
	e := fileEntry{Size: fi.Size(), MTime: fi.ModTime().UnixNano(), Hash: hex.EncodeToString(sum[:])}
	if p, ok := prev[rel]; ok && p.Hash == e.Hash {
		e.Edges = p.Edges
		return e, false, nil
	}
	mode := parser.ImportsOnly | parser.SkipObjectResolution
	if literals != nil {
		mode = parser.SkipObjectResolution
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, abs, data, mode)
	if err != nil {
		return fileEntry{}, false, fmt.Errorf("archcheck: parse %s: %w", rel, err)
	}
	scope := EdgeProd
	if strings.HasSuffix(rel, "_test.go") {
		scope = EdgeTest
	}
	pkg := packagePath(u, rel)
	if scope == EdgeTest && strings.HasSuffix(f.Name.Name, "_test") {
		pkg += "_test" // external test package: its own node in the package graph
	}
	pos := func(p token.Pos) Position {
		pp := fset.Position(p)
		return Position{File: rel, Line: pp.Line, Col: pp.Column}
	}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return fileEntry{}, false, fmt.Errorf("archcheck: %s: bad import %s", rel, imp.Path.Value)
		}
		e.Edges = append(e.Edges, Edge{From: unit, Pkg: pkg, Import: path, Scope: scope, Pos: pos(imp.Path.Pos())})
	}
	if literals != nil && scope == EdgeProd {
		importLits := map[token.Pos]bool{}
		for _, imp := range f.Imports {
			importLits[imp.Path.Pos()] = true
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || importLits[lit.Pos()] {
				return true
			}
			if v, err := strconv.Unquote(lit.Value); err == nil && len(strings.Fields(v)) > 0 && literals(strings.Fields(v)[0]) {
				e.Edges = append(e.Edges, Edge{From: unit, Pkg: pkg, Import: strings.Fields(v)[0], Scope: EdgeLiteral, Pos: pos(lit.Pos())})
			}
			return true
		})
	}
	return e, true, nil
}

// packagePath derives the import path of the package holding the
// repository-relative file rel of unit u.
func packagePath(u Unit, rel string) string {
	dir := path.Dir(rel)
	sub := strings.TrimPrefix(strings.TrimPrefix(dir, u.Dir), "/")
	if dir == u.Dir || sub == "" {
		return u.Path
	}
	return u.Path + "/" + sub
}

// orphans reports one ARCH-W001 finding per top-level directory holding Go
// files that belong to no go.work module.
func (c *Contract) orphans(root string) ([]Finding, error) {
	mods, err := WorkModules(root)
	if err != nil {
		return nil, err
	}
	inMod := func(rel string) bool {
		for _, m := range mods {
			if rel == m || strings.HasPrefix(rel, m+"/") {
				return true
			}
		}
		return false
	}
	counts := map[string]int{}
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p != root && (skipDir(d.Name()) || inMod(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(rel, ".go") {
			top, _, _ := strings.Cut(rel, "/")
			counts[top]++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r := c.Rule(RuleOrphanCode)
	var out []Finding
	for dir, n := range counts {
		out = append(out, Finding{Rule: RuleOrphanCode, Severity: r.Severity, Pos: Position{File: dir},
			Message: fmt.Sprintf("%d Go file(s) under %s belong to no go.work module; no gate compiles them", n, dir), Remediation: r.Remediation})
	}
	return out, nil
}

func readCache(path string) (*cacheFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no usable cache: %v", err)
	}
	var cf cacheFile
	if err := json.Unmarshal(data, &cf); err != nil || cf.Schema != cacheSchema || cf.Files == nil {
		return nil, fmt.Errorf("cache is corrupt or from another version")
	}
	return &cf, nil
}

func writeCache(path string, cf cacheFile) error {
	data, err := json.Marshal(cf)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
