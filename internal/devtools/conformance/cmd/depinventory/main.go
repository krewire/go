// Command depinventory generates the reproducible dependency inventory of the
// Go workspace (krewire/go#859): for every go.work module it separates
// production, test, and tooling imports from manifest-only go.mod
// requirements, classifies every external module against the dependency
// policy and the official-driver registry of the architecture contract, and
// records the architecture validator findings at the inventoried commit.
//
// From the repository root:
//
//	go run ./internal/devtools/conformance/cmd/depinventory
//
// writes docs/foundation/dependency-inventory.json and
// docs/foundation/dependency-inventory.md. It runs `go list -deps -test
// -json` once per platform in DefaultPlatforms,
// `GOWORK=off go mod why -m` per module, and the archcheck analyzer; the
// results depend only on the commit, the Go toolchain, and the module proxy
// (it may download modules).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"pkg.krewire.com/go/internal/devtools/conformance/archcheck"
)

// Schema identifies the JSON format.
const Schema = "krewire.dependency-inventory/v1"

// Default output paths, repository-relative.
const (
	DefaultJSON = "docs/foundation/dependency-inventory.json"
	DefaultMD   = "docs/foundation/dependency-inventory.md"
)

// Platform is one build configuration the import graph is listed for.
type Platform struct {
	GOOS, GOARCH string
	CGO          bool
}

func (p Platform) String() string {
	s := p.GOOS + "/" + p.GOARCH
	if p.CGO {
		s += "+cgo"
	}
	return s
}

// DefaultPlatforms covers the CI targets, the wasm client runtime, and the
// cgo-only files (for example the WebP encoder) that pure-Go builds skip.
var DefaultPlatforms = []Platform{
	{"linux", "amd64", false}, {"linux", "amd64", true}, {"darwin", "arm64", false},
	{"windows", "amd64", false}, {"js", "wasm", false},
}

// Inventory is the generated document.
type Inventory struct {
	Schema          string           `json:"schema"`
	Commit          string           `json:"commit"`
	Dirty           bool             `json:"dirty"`
	GoVersion       string           `json:"goVersion"`
	ContractVersion string           `json:"contractVersion"`
	ManifestDigest  string           `json:"manifestDigest"`
	Platforms       []string         `json:"platforms"`
	Modules         []Module         `json:"modules"`
	External        []External       `json:"external"`
	Drivers         []DriverClosure  `json:"drivers"`
	Findings        map[string][]Hit `json:"findings"` // rule ID -> blocking findings
}

// Module is one workspace module.
type Module struct {
	Dir         string    `json:"dir"`
	Path        string    `json:"path"`
	Layer       int       `json:"layer"`
	Requires    []Require `json:"requires"`
	DirectProd  []Use     `json:"directProd"`  // external packages imported by non-test files (any build tag)
	DirectTest  []Use     `json:"directTest"`  // external packages imported only by test files
	ClosureProd []string  `json:"closureProd"` // module@version in the production build closure (any listed platform)
	ClosureTest []string  `json:"closureTest"` // module@version only in the test closure
	Tooling     []string  `json:"tooling"`     // tool directives and go:generate commands that run external modules
	Undeclared  []string  `json:"undeclared"`  // external modules in the closure that this go.mod does not require (resolved through go.work)
}

// Require is one go.mod requirement with its observed usage.
type Require struct {
	Module   string   `json:"module"`
	Version  string   `json:"version"`
	Indirect bool     `json:"indirect"`
	Usage    string   `json:"usage"` // prod-direct, prod-transitive, test-only, tooling, manifest-only
	Why      []string `json:"why,omitempty"`
}

// Use is an external package and the first-party packages importing it.
type Use struct {
	Import    string   `json:"import"`
	Module    string   `json:"module"`
	Importers []string `json:"importers"`
}

// External aggregates one external module across the workspace.
type External struct {
	Module         string   `json:"module"`
	Versions       []string `json:"versions"` // selected versions seen in build closures, else required versions
	Classification string   `json:"classification"`
	Disposition    string   `json:"disposition"`
	Driver         string   `json:"driver,omitempty"`
	ProdIn         []string `json:"prodIn,omitempty"`         // modules whose production closure contains it
	DirectIn       []string `json:"directIn,omitempty"`       // modules importing it directly (prod or test)
	TestOnlyIn     []string `json:"testOnlyIn,omitempty"`     // modules whose test closure only contains it
	ManifestOnlyIn []string `json:"manifestOnlyIn,omitempty"` // modules requiring it without using it
}

// DriverClosure compares a driver record's closure with the measured one.
type DriverClosure struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Module   string   `json:"module"`
	Recorded []string `json:"recorded"`
	Measured []string `json:"measured"` // modules (excluding the driver) the importer packages compile, any listed platform
	Missing  []string `json:"missing"`  // measured but not recorded
	Extra    []string `json:"extra"`    // recorded but not measured
}

// Hit is one validator finding.
type Hit struct {
	Pos      string `json:"pos"`
	Importer string `json:"importer"`
	Target   string `json:"target"`
	Message  string `json:"message"`
}

// Classifications.
const (
	ClassDriverApproved = "verified official driver (approved)"
	ClassDriverProposed = "official-driver candidate (unverified, needs maintainer decision)"
	ClassDriverRejected = "prohibited: fails the official-driver provenance criterion"
	ClassClosure        = "driver transitive closure"
	ClassProhibited     = "prohibited third-party (no driver record)"
	ClassTestOnly       = "test-only third-party (prohibited: test imports are governed)"
	ClassManifestOnly   = "manifest-only requirement (not imported by any build)"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("depinventory", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "repository root (default: nearest directory with go.work)")
	outJSON := fs.String("json", DefaultJSON, "JSON output, relative to -root")
	outMD := fs.String("md", DefaultMD, "Markdown output, relative to -root")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *root == "" {
		r, err := findRoot()
		if err != nil {
			fmt.Fprintln(stderr, "depinventory:", err)
			return 2
		}
		*root = r
	}
	inv, err := Build(*root, DefaultPlatforms, []string{*outJSON, *outMD})
	if err != nil {
		fmt.Fprintln(stderr, "depinventory:", err)
		return 1
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(*root, filepath.FromSlash(p))
	}
	data, _ := json.MarshalIndent(inv, "", "  ")
	if err := os.WriteFile(abs(*outJSON), append(data, '\n'), 0o644); err != nil {
		fmt.Fprintln(stderr, "depinventory:", err)
		return 1
	}
	if err := os.WriteFile(abs(*outMD), []byte(inv.Markdown()), 0o644); err != nil {
		fmt.Fprintln(stderr, "depinventory:", err)
		return 1
	}
	fmt.Fprintf(stdout, "depinventory: %d modules, %d external modules at %s (dirty=%v) -> %s, %s\n",
		len(inv.Modules), len(inv.External), inv.Commit, inv.Dirty, *outJSON, *outMD)
	return 0
}

// listPkg is the subset of `go list -json` output the inventory uses.
type listPkg struct {
	ImportPath string
	Standard   bool
	ForTest    string
	Module     *struct {
		Path    string
		Version string
		Main    bool
	}
	Deps []string
}

// Build computes the inventory. Paths in exclude are ignored by the dirty
// check (the outputs themselves).
func Build(root string, platforms []Platform, exclude []string) (*Inventory, error) {
	c, err := archcheck.LoadContract(filepath.Join(root, archcheck.DefaultContractPath))
	if err != nil {
		return nil, err
	}
	inv := &Inventory{Schema: Schema, ContractVersion: c.Version, Findings: map[string][]Hit{}}
	if inv.Commit, err = git(root, "rev-parse", "HEAD"); err != nil {
		return nil, err
	}
	status, err := git(root, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(status, "\n") {
		if len(line) > 3 && !slices.Contains(exclude, strings.TrimSpace(line[3:])) {
			inv.Dirty = true
		}
	}
	if inv.GoVersion, err = goCmd(root, nil, "env", "GOVERSION"); err != nil {
		return nil, err
	}
	if inv.ManifestDigest, err = archcheck.ManifestDigest(root); err != nil {
		return nil, err
	}

	units := c.CoreUnits()
	var patterns []string
	for _, u := range units {
		patterns = append(patterns, u.Path+"/...")
	}
	isFirst := func(p string) bool { return c.Resolve(p) != nil || strings.HasPrefix(p, "pkg.krewire.com/") }

	// Build closures per platform.
	modOf := map[string]string{} // external package -> module@version
	prod := map[string]map[string]bool{}
	test := map[string]map[string]bool{}
	adapter := map[string]map[string]bool{} // first-party package -> external modules it compiles
	for _, u := range units {
		prod[u.Path], test[u.Path] = map[string]bool{}, map[string]bool{}
	}
	for _, p := range platforms {
		inv.Platforms = append(inv.Platforms, p.String())
		cgo := "0"
		if p.CGO {
			cgo = "1"
		}
		env := []string{"GOOS=" + p.GOOS, "GOARCH=" + p.GOARCH, "CGO_ENABLED=" + cgo}
		out, err := goCmd(root, env, append([]string{"list", "-e", "-deps", "-test", "-json=ImportPath,Standard,ForTest,Module,Deps"}, patterns...)...)
		if err != nil {
			return nil, fmt.Errorf("go list (%s): %w", p, err)
		}
		var pkgs []listPkg
		dec := json.NewDecoder(strings.NewReader(out))
		for dec.More() {
			var lp listPkg
			if err := dec.Decode(&lp); err != nil {
				return nil, err
			}
			pkgs = append(pkgs, lp)
			base := stripVariant(lp.ImportPath)
			if !lp.Standard && lp.Module != nil && !isFirst(lp.Module.Path) {
				modOf[base] = lp.Module.Path + "@" + lp.Module.Version
			}
		}
		for _, lp := range pkgs {
			if lp.Standard || lp.Module == nil || !isFirst(lp.ImportPath) || strings.HasSuffix(lp.ImportPath, ".test") {
				continue
			}
			u := c.Resolve(stripVariant(lp.ImportPath))
			if u == nil {
				continue
			}
			testVariant := lp.ForTest != "" || stripVariant(lp.ImportPath) != lp.ImportPath
			for _, d := range lp.Deps {
				mv, ok := modOf[stripVariant(d)]
				if !ok {
					continue
				}
				if testVariant {
					test[u.Path][mv] = true
				} else {
					prod[u.Path][mv] = true
					if adapter[lp.ImportPath] == nil {
						adapter[lp.ImportPath] = map[string]bool{}
					}
					adapter[lp.ImportPath][mv] = true
				}
			}
		}
	}

	// Direct imports (all build tags) and findings from the analyzer.
	rep, err := c.Scan(root, archcheck.Options{})
	if err != nil {
		return nil, err
	}
	graph, err := directImports(c, root)
	if err != nil {
		return nil, err
	}
	for _, f := range rep.Findings {
		if f.Severity != "error" {
			continue
		}
		inv.Findings[f.Rule] = append(inv.Findings[f.Rule], Hit{Pos: f.Pos.String(), Importer: f.Importer, Target: f.Target, Message: f.Message})
	}

	ext := map[string]*External{}
	get := func(mod string) *External {
		if ext[mod] == nil {
			ext[mod] = &External{Module: mod}
		}
		return ext[mod]
	}
	moduleOfImport := func(imp string, closure map[string]bool) string {
		if mv, ok := modOf[imp]; ok {
			m, _, _ := strings.Cut(mv, "@")
			return m
		}
		best := ""
		for mv := range closure {
			m, _, _ := strings.Cut(mv, "@")
			if (imp == m || strings.HasPrefix(imp, m+"/")) && len(m) > len(best) {
				best = m
			}
		}
		if best == "" {
			return imp
		}
		return best
	}

	for _, u := range units {
		m := Module{Dir: u.Dir, Path: u.Path, Layer: u.Layer, Tooling: []string{}, Undeclared: []string{}}
		closureAll := map[string]bool{}
		maps.Copy(closureAll, prod[u.Path])
		maps.Copy(closureAll, test[u.Path])
		m.ClosureProd = slices.Sorted(maps.Keys(prod[u.Path]))
		for mv := range test[u.Path] {
			if !prod[u.Path][mv] {
				m.ClosureTest = append(m.ClosureTest, mv)
			}
		}
		slices.Sort(m.ClosureTest)

		directProd, directTest := map[string]*Use{}, map[string]*Use{}
		for _, e := range graph[u.Path] {
			if archcheck.IsStdlib(e.Import) || isFirst(e.Import) {
				continue
			}
			target := directProd
			if e.Scope == archcheck.EdgeTest {
				target = directTest
			}
			use := target[e.Import]
			if use == nil {
				use = &Use{Import: e.Import, Module: moduleOfImport(e.Import, closureAll)}
				target[e.Import] = use
			}
			if !slices.Contains(use.Importers, e.Pkg) {
				use.Importers = append(use.Importers, e.Pkg)
			}
		}
		for k := range directTest {
			if directProd[k] != nil {
				delete(directTest, k)
			}
		}
		m.DirectProd, m.DirectTest = sortedUses(directProd), sortedUses(directTest)

		data, err := os.ReadFile(filepath.Join(root, u.Dir, "go.mod"))
		if err != nil {
			return nil, err
		}
		m.Tooling = append(m.Tooling, toolDirectives(data)...)
		gen, err := externalGenerate(root, u.Dir, isFirst)
		if err != nil {
			return nil, err
		}
		m.Tooling = append(m.Tooling, gen...)
		required := map[string]bool{}
		var reqMods []string
		for _, r := range archcheck.ParseRequires(data) {
			if isFirst(r.Module) {
				continue
			}
			required[r.Module] = true
			reqMods = append(reqMods, r.Module)
			usage := "manifest-only"
			directly := slices.ContainsFunc(m.DirectProd, func(x Use) bool { return x.Module == r.Module })
			switch {
			case directly:
				usage = "prod-direct"
			case inClosure(prod[u.Path], r.Module):
				usage = "prod-transitive"
			case inClosure(test[u.Path], r.Module):
				usage = "test-only"
			case slices.ContainsFunc(m.Tooling, func(t string) bool { return strings.Contains(t, r.Module) }):
				usage = "tooling"
			}
			m.Requires = append(m.Requires, Require{Module: r.Module, Version: r.Version, Indirect: r.Indirect, Usage: usage})
			e := get(r.Module)
			if usage == "manifest-only" {
				e.ManifestOnlyIn = append(e.ManifestOnlyIn, u.Dir)
			}
			if !inClosure(closureAll, r.Module) {
				e.Versions = appendUnique(e.Versions, r.Version)
			}
		}
		if len(reqMods) > 0 {
			why, err := modWhy(root, u.Dir, reqMods)
			if err != nil {
				return nil, err
			}
			for i := range m.Requires {
				m.Requires[i].Why = why[m.Requires[i].Module]
			}
		}
		for mv := range closureAll {
			mod, ver, _ := strings.Cut(mv, "@")
			e := get(mod)
			e.Versions = appendUnique(e.Versions, ver)
			if prod[u.Path][mv] {
				e.ProdIn = appendUnique(e.ProdIn, u.Dir)
			} else if !inClosure(prod[u.Path], mod) {
				e.TestOnlyIn = appendUnique(e.TestOnlyIn, u.Dir)
			}
			if !required[mod] {
				m.Undeclared = appendUnique(m.Undeclared, mod)
			}
		}
		for _, use := range append(slices.Clone(m.DirectProd), m.DirectTest...) {
			get(use.Module).DirectIn = appendUnique(get(use.Module).DirectIn, u.Dir)
		}
		slices.Sort(m.Undeclared)
		for _, p := range []*[]string{&m.ClosureProd, &m.ClosureTest} {
			if *p == nil {
				*p = []string{}
			}
		}
		if m.Requires == nil {
			m.Requires = []Require{}
		}
		inv.Modules = append(inv.Modules, m)
	}

	for _, e := range ext {
		classify(c, e)
		for _, s := range [][]string{e.Versions, e.ProdIn, e.DirectIn, e.TestOnlyIn, e.ManifestOnlyIn} {
			slices.Sort(s)
		}
		inv.External = append(inv.External, *e)
	}
	sort.Slice(inv.External, func(i, j int) bool { return inv.External[i].Module < inv.External[j].Module })

	for _, d := range c.Drivers {
		dc := DriverClosure{ID: d.ID, Status: d.Status, Module: d.Module, Recorded: slices.Clone(d.Closure), Missing: []string{}, Extra: []string{}}
		measured := map[string]bool{}
		for _, imp := range d.Importers {
			for mv := range adapter[imp] {
				if m, _, _ := strings.Cut(mv, "@"); m != d.Module {
					measured[mv] = true
				}
			}
		}
		dc.Measured = append([]string{}, slices.Sorted(maps.Keys(measured))...)
		for _, mv := range dc.Measured {
			if !slices.Contains(dc.Recorded, mv) {
				dc.Missing = append(dc.Missing, mv)
			}
		}
		for _, mv := range dc.Recorded {
			if !measured[mv] {
				dc.Extra = append(dc.Extra, mv)
			}
		}
		inv.Drivers = append(inv.Drivers, dc)
	}
	return inv, nil
}

func classify(c *archcheck.Contract, e *External) {
	if d := c.DriverFor(e.Module); d != nil && d.Module == e.Module {
		e.Driver = d.ID
		switch d.Status {
		case archcheck.DriverApproved:
			e.Classification, e.Disposition = ClassDriverApproved, "Allowed only in "+strings.Join(d.Importers, ", ")+"."
		case archcheck.DriverProposed:
			e.Classification, e.Disposition = ClassDriverProposed, "Blocked until a maintainer approves "+d.ID+" (see its record); keep it confined to "+strings.Join(d.Importers, ", ")+"."
		default:
			e.Classification, e.Disposition = ClassDriverRejected, "Remove or replace in phase 2, or amend the policy; see "+d.ID+"."
		}
		return
	}
	for _, d := range c.Drivers {
		for _, cl := range d.Closure {
			if m, _, _ := strings.Cut(cl, "@"); m == e.Module {
				e.Driver = d.ID
				e.Classification = ClassClosure
				e.Disposition = "Allowed only as part of " + d.ID + " while that record is approved (status: " + d.Status + "); never imported directly."
				if len(e.DirectIn) > 0 {
					e.Disposition += " Also imported directly by first-party code: prohibited (ARCH-P001)."
				}
				return
			}
		}
	}
	switch {
	case len(e.ProdIn) > 0 || (len(e.DirectIn) > 0 && len(e.TestOnlyIn) == 0):
		e.Classification, e.Disposition = ClassProhibited, "Remove from the governed libraries in phase 2 (replace with the standard library or first-party code)."
	case len(e.TestOnlyIn) > 0:
		e.Classification, e.Disposition = ClassTestOnly, "Remove in phase 2; it reaches the build only through tests or through a prohibited dependency's tests."
	default:
		e.Classification, e.Disposition = ClassManifestOnly, "Drop with `go mod tidy` once the code that pulled it in is gone."
	}
}

func inClosure(set map[string]bool, mod string) bool {
	for mv := range set {
		if m, _, _ := strings.Cut(mv, "@"); m == mod {
			return true
		}
	}
	return false
}

func appendUnique(s []string, v string) []string {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}

func sortedUses(m map[string]*Use) []Use {
	out := []Use{}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		u := *m[k]
		slices.Sort(u.Importers)
		out = append(out, u)
	}
	return out
}

// stripVariant turns "p [q.test]" into "p".
func stripVariant(p string) string {
	if i := strings.Index(p, " ["); i >= 0 {
		return p[:i]
	}
	return p
}

// directImports re-runs the analyzer's file scan to get every import edge
// (all build tags, test files included), grouped by unit.
func directImports(c *archcheck.Contract, root string) (map[string][]archcheck.Edge, error) {
	g, err := c.Edges(root)
	if err != nil {
		return nil, err
	}
	out := map[string][]archcheck.Edge{}
	for _, e := range g.Edges {
		if e.Scope == archcheck.EdgeProd || e.Scope == archcheck.EdgeTest {
			out[e.From] = append(out[e.From], e)
		}
	}
	return out, nil
}

func toolDirectives(gomod []byte) []string {
	var out []string
	inBlock := false
	for _, raw := range strings.Split(string(gomod), "\n") {
		line, _, _ := strings.Cut(raw, "//")
		line = strings.TrimSpace(line)
		switch {
		case line == "tool (":
			inBlock = true
		case inBlock && line == ")":
			inBlock = false
		case inBlock && line != "":
			out = append(out, "tool "+line)
		case strings.HasPrefix(line, "tool "):
			out = append(out, line)
		}
	}
	return out
}

// externalGenerate lists go:generate directives that `go run` a non-first-party package.
func externalGenerate(root, dir string, isFirst func(string) bool) ([]string, error) {
	var out []string
	err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != filepath.Join(root, dir) && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			rest, ok := strings.CutPrefix(line, "//go:generate go run ")
			if !ok {
				continue
			}
			target := strings.Fields(rest)[0]
			if !strings.HasPrefix(target, ".") && strings.Contains(strings.Split(target, "/")[0], ".") && !isFirst(target) {
				rel, _ := filepath.Rel(root, p)
				out = append(out, "go:generate "+target+" ("+filepath.ToSlash(rel)+")")
			}
		}
		return sc.Err()
	})
	return out, err
}

// modWhy runs `go mod why -m` in a module directory with GOWORK=off, so the
// answer describes the module as a standalone consumer resolves it (its own
// go.mod, sibling modules at their required versions), and returns the
// shortest import chain per required module (nil when the module does not
// need it).
func modWhy(root, dir string, mods []string) (map[string][]string, error) {
	out, err := goCmd(filepath.Join(root, dir), []string{"GOWORK=off"}, append([]string{"mod", "why", "-m"}, mods...)...)
	if err != nil {
		return nil, fmt.Errorf("go mod why in %s: %w", dir, err)
	}
	res := map[string][]string{}
	var cur string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "# "):
			cur = strings.TrimPrefix(line, "# ")
		case cur != "" && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "("):
			res[cur] = append(res[cur], strings.TrimSpace(line))
		}
	}
	return res, nil
}

func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func goCmd(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %v: %s", strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.work above the working directory; pass -root")
		}
		dir = parent
	}
}
