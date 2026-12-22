package archcheck

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Edge scopes. A literal edge is a string literal that names an import path;
// it is checked only by ARCH-L005. A manifest edge is a go.mod requirement;
// it is checked only by ARCH-P002.
const (
	EdgeProd     = "prod"
	EdgeTest     = "test"
	EdgeLiteral  = "literal"
	EdgeManifest = "manifest"
)

// Position locates a finding in the repository.
type Position struct {
	File string `json:"file,omitempty"` // repository-relative, slash-separated
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
}

func (p Position) String() string {
	if p.File == "" {
		return "-"
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col)
}

// Edge is one dependency from a unit to an import path (or, for manifest
// edges, to a required module).
type Edge struct {
	From   string   `json:"from"`          // unit path
	Pkg    string   `json:"pkg,omitempty"` // importing package; external test packages end in "_test"
	Import string   `json:"import"`        // imported package, or required module for manifest edges
	Scope  string   `json:"scope"`         // EdgeProd, EdgeTest, EdgeLiteral, EdgeManifest
	Pos    Position `json:"pos"`
	// Version and Indirect describe manifest edges only.
	Version  string `json:"version,omitempty"`
	Indirect bool   `json:"indirect,omitempty"`
}

// importer names the importing side of an edge for diagnostics: the package
// when known, otherwise the unit.
func (e Edge) importer() string {
	if e.Pkg != "" {
		return e.Pkg
	}
	return e.From
}

// Graph is the input to Evaluate.
type Graph struct {
	Edges []Edge
}

// Finding is one rule result.
type Finding struct {
	Rule        string   `json:"rule"`
	Severity    string   `json:"severity"` // error, warning, excepted
	Pos         Position `json:"pos"`
	From        string   `json:"from,omitempty"`     // importing unit
	Importer    string   `json:"importer,omitempty"` // importing package (or unit when unknown)
	Target      string   `json:"target,omitempty"`   // imported package or required module
	Message     string   `json:"message"`
	Remediation string   `json:"remediation,omitempty"`
	Exception   string   `json:"exception,omitempty"`
	Owner       string   `json:"owner,omitempty"`
}

// Blocking reports whether the finding fails a gate.
func (f Finding) Blocking() bool { return f.Severity == "error" }

// EvalOptions configures Evaluate.
type EvalOptions struct {
	// Now decides whether exceptions have expired; zero means time.Now().
	Now time.Time
	// Partial disables the stale-exception check, which is only sound when
	// the graph covers the whole repository.
	Partial bool
}

// Evaluate checks g against the contract and returns sorted findings.
func (c *Contract) Evaluate(g *Graph, opts EvalOptions) []Finding {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	usedDriver := map[string]bool{}
	var raw []rawFinding
	for _, e := range g.Edges {
		fs, drv := c.checkEdge(e, now)
		raw = append(raw, fs...)
		if drv != "" {
			usedDriver[drv] = true
		}
	}
	raw = append(raw, c.checkCycles(g)...)
	raw = append(raw, c.checkPackageCycles(g)...)

	used := map[string]bool{}
	expired := map[string]bool{}
	var out []Finding
	for _, r := range raw {
		rule := c.Rule(r.rule)
		f := Finding{Rule: r.rule, Severity: rule.Severity, Pos: r.edge.Pos, From: r.edge.From, Importer: r.edge.importer(),
			Target: r.edge.Import, Message: r.msg, Remediation: rule.Remediation}
		if ex := c.matchException(r); ex != nil {
			used[ex.ID] = true
			f.Exception, f.Owner = ex.ID, ex.Owner
			if isExpired(ex.ReviewBy, now) {
				expired[ex.ID] = true
			} else {
				f.Severity = "excepted"
			}
		}
		out = append(out, f)
	}
	for _, ex := range c.Exceptions {
		switch {
		case expired[ex.ID] || (isExpired(ex.ReviewBy, now) && !used[ex.ID] && !opts.Partial):
			out = append(out, c.exceptionFinding(RuleExceptionExpired, ex,
				fmt.Sprintf("exception %s (%s %s -> %s) passed its review date %s", ex.ID, ex.Rule, ex.From, ex.To, ex.ReviewBy)))
		case !used[ex.ID] && !opts.Partial:
			out = append(out, c.exceptionFinding(RuleExceptionStale, ex,
				fmt.Sprintf("exception %s (%s %s -> %s) matches no finding; remove it", ex.ID, ex.Rule, ex.From, ex.To)))
		}
	}
	for _, d := range c.Drivers {
		if d.Status != DriverApproved {
			continue
		}
		switch {
		case isExpired(d.ReviewBy, now):
			out = append(out, c.driverFinding(RuleExceptionExpired, d,
				fmt.Sprintf("official-driver record %s (%s %s) passed its review date %s; it permits nothing until it is re-reviewed", d.ID, d.Module, d.Version, d.ReviewBy)))
		case !usedDriver[d.ID] && !opts.Partial:
			out = append(out, c.driverFinding(RuleExceptionStale, d,
				fmt.Sprintf("official-driver record %s (%s) is approved but no listed importer imports it; remove or narrow the record", d.ID, d.Module)))
		}
	}
	SortFindings(out)
	return out
}

func (c *Contract) driverFinding(rule string, d Driver, msg string) Finding {
	r := c.Rule(rule)
	return Finding{Rule: rule, Severity: r.Severity, Pos: Position{File: DefaultContractPath},
		Target: d.Module, Message: msg, Remediation: r.Remediation, Exception: d.ID, Owner: d.Maintainer}
}

func (c *Contract) exceptionFinding(rule string, ex Exception, msg string) Finding {
	r := c.Rule(rule)
	return Finding{Rule: rule, Severity: r.Severity, Pos: Position{File: DefaultContractPath}, From: ex.From,
		Target: ex.To, Message: msg, Remediation: r.Remediation, Exception: ex.ID, Owner: ex.Owner}
}

// SortFindings orders findings deterministically.
func SortFindings(fs []Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		if a.Pos.File != b.Pos.File {
			return a.Pos.File < b.Pos.File
		}
		if a.Pos.Line != b.Pos.Line {
			return a.Pos.Line < b.Pos.Line
		}
		if a.Pos.Col != b.Pos.Col {
			return a.Pos.Col < b.Pos.Col
		}
		return a.Target < b.Target
	})
}

type rawFinding struct {
	rule string
	edge Edge
	msg  string
}

// checkEdge applies the per-edge rules. It returns the ID of the approved
// driver record that permitted a third-party edge, if any.
func (c *Contract) checkEdge(e Edge, now time.Time) ([]rawFinding, string) {
	if e.Scope == EdgeManifest {
		return c.checkRequire(e, now)
	}
	if IsStdlib(e.Import) {
		return nil, ""
	}
	from := c.Resolve(e.From)
	if from == nil {
		return []rawFinding{{RulePortAdapter, e, fmt.Sprintf("%s is not a unit declared in the contract", e.From)}}, ""
	}
	to := c.Resolve(e.Import)
	if to != nil && to.Path == from.Path {
		return nil, ""
	}
	imp := e.importer()
	if e.Scope == EdgeLiteral {
		if c.literalAllowed(from, to, e.Import) {
			return nil, ""
		}
		return []rawFinding{{RuleFoundationLiteral, e, fmt.Sprintf("foundation-literal: %s (layer %d) names %q in a string literal, which is not in a lower layer", imp, from.Layer, e.Import)}}, ""
	}
	var out []rawFinding
	for _, fe := range c.ForbiddenEdges {
		if fe.From == from.Path && hasPathPrefix(e.Import, fe.To) {
			out = append(out, rawFinding{RuleForbiddenEdge, e, fmt.Sprintf("forbidden edge: %s imports %s; %s must not import %s: %s", imp, e.Import, from.Path, fe.To, fe.Rationale)})
		}
	}
	if to != nil {
		switch {
		case to.Layer > from.Layer:
			out = append(out, rawFinding{RuleDownward, e, fmt.Sprintf("upward dependency: %s (unit %s, layer %d) imports %s (unit %s, layer %d); imports may only target the same or a lower layer",
				imp, from.Path, from.Layer, e.Import, to.Path, to.Layer)})
		case to.Layer == from.Layer:
			if l, _ := c.Layer(from.Layer); l.Intra == IntraIsolated {
				out = append(out, rawFinding{RulePeerIsolation, e, fmt.Sprintf("peer isolation: %s imports %s; %s and %s are isolated peers in layer %d",
					imp, e.Import, from.Path, to.Path, l.ID)})
			}
		}
	}
	if from.Kind != KindCore {
		return out, ""
	}
	if to != nil {
		if to.Kind != KindCore {
			out = append(out, rawFinding{RulePortAdapter, e, fmt.Sprintf("third-party dependency: governed unit %s: %s imports %s (%s unit %s, outside the governed libraries)",
				from.Path, imp, e.Import, to.Kind, to.Path)})
		}
		return out, ""
	}
	d := c.DriverFor(e.Import)
	switch {
	case d == nil:
		out = append(out, rawFinding{RulePortAdapter, e, fmt.Sprintf("third-party dependency: %s imports %s, which is neither the standard library, a first-party unit, nor an approved official driver",
			imp, e.Import)})
	case d.Status != DriverApproved:
		out = append(out, rawFinding{RulePortAdapter, e, fmt.Sprintf("third-party dependency: %s imports %s; driver record %s for %s is %s, not approved",
			imp, e.Import, d.ID, d.Module, d.Status)})
	case isExpired(d.ReviewBy, now):
		out = append(out, rawFinding{RulePortAdapter, e, fmt.Sprintf("third-party dependency: %s imports %s; driver record %s expired on %s",
			imp, e.Import, d.ID, d.ReviewBy)})
	case !slices.ContainsFunc(d.Packages, func(p string) bool { return hasPathPrefix(e.Import, p) }):
		out = append(out, rawFinding{RulePortAdapter, e, fmt.Sprintf("third-party dependency: %s imports %s; driver record %s permits only %s",
			imp, e.Import, d.ID, strings.Join(d.Packages, ", "))})
	case !slices.Contains(d.Importers, strings.TrimSuffix(e.Pkg, "_test")):
		out = append(out, rawFinding{RulePortAdapter, e, fmt.Sprintf("third-party dependency: %s imports driver %s outside its adapter boundary; driver record %s permits only %s",
			imp, e.Import, d.ID, strings.Join(d.Importers, ", "))})
	default:
		return out, d.ID
	}
	return out, ""
}

// checkRequire applies ARCH-P002 to one go.mod requirement of a governed
// unit: first-party modules are allowed; a third-party module is allowed only
// as an approved driver of one of the unit's packages at the recorded
// version, or as a recorded closure module of such a driver.
func (c *Contract) checkRequire(e Edge, now time.Time) ([]rawFinding, string) {
	from := c.Resolve(e.From)
	if from == nil || from.Kind != KindCore || c.Resolve(e.Import) != nil || hasPathPrefix(e.Import, firstPartyPrefix) {
		return nil, ""
	}
	kind := "direct"
	if e.Indirect {
		kind = "indirect"
	}
	var drivers []*Driver
	for i := range c.Drivers {
		d := &c.Drivers[i]
		if d.Status == DriverApproved && !isExpired(d.ReviewBy, now) &&
			slices.ContainsFunc(d.Importers, func(p string) bool { return hasPathPrefix(p, from.Path) }) {
			drivers = append(drivers, d)
		}
	}
	for _, d := range drivers {
		if d.Module == e.Import {
			if d.Version == e.Version {
				return nil, ""
			}
			return []rawFinding{{RuleManifest, e, fmt.Sprintf("manifest: %s/go.mod requires driver %s %s, but driver record %s approves exactly %s",
				from.Dir, e.Import, e.Version, d.ID, d.Version)}}, ""
		}
		for _, cl := range d.Closure {
			if cl == e.Import+"@"+e.Version {
				return nil, ""
			}
		}
	}
	return []rawFinding{{RuleManifest, e, fmt.Sprintf("manifest: %s/go.mod requires %s %s (%s), which is neither first-party, an approved official driver of this unit, nor in an approved driver's recorded closure",
		from.Dir, e.Import, e.Version, kind)}}, ""
}

// firstPartyPrefix is the import-path root of every Krewire Go library
// module; requirements under it are first-party even when the module is not
// a unit of this workspace.
const firstPartyPrefix = "pkg.krewire.com"

// literalAllowed: a foundation-layer unit may name only units in its own or a
// lower layer, mirroring the import rule; units outside the foundation layer
// are not checked.
func (c *Contract) literalAllowed(from, to *Unit, lit string) bool {
	if from.Layer != c.FoundationLayer() {
		return true
	}
	if to == nil {
		return !strings.HasPrefix(lit, "github.com/krewire/")
	}
	return to.Layer <= from.Layer
}

// checkCycles reports each strongly connected component of the unit graph
// (prod and test edges) with more than one unit, with one concrete cycle and
// the import that witnesses each hop.
func (c *Contract) checkCycles(g *Graph) []rawFinding {
	adj := map[string][]string{}
	witness := map[[2]string]Edge{}
	for _, e := range g.Edges {
		if e.Scope == EdgeLiteral || e.Scope == EdgeManifest || IsStdlib(e.Import) {
			continue
		}
		from, to := c.Resolve(e.From), c.Resolve(e.Import)
		if from == nil || to == nil || from.Path == to.Path {
			continue
		}
		addWitness(adj, witness, from.Path, to.Path, e)
	}
	var out []rawFinding
	for _, scc := range tarjan(adj) {
		if len(scc) < 2 {
			continue
		}
		cycle, hops := shortestCycle(scc, adj, witness)
		out = append(out, rawFinding{RuleAcyclic, hops[0], fmt.Sprintf("module cycle: %s%s; via %s",
			strings.Join(cycle, " -> "), members(scc), describeHops(hops))})
	}
	return out
}

// checkPackageCycles reports import cycles between packages of one unit
// (prod and test edges; an in-package test file belongs to its package, an
// external test package is its own node). A package cycle that spans units is
// also a unit cycle and is reported once, by ARCH-L003. Every file is
// considered regardless of build tags, so a cycle that only some build
// configurations see is reported too.
func (c *Contract) checkPackageCycles(g *Graph) []rawFinding {
	adj := map[string][]string{}
	witness := map[[2]string]Edge{}
	for _, e := range g.Edges {
		if e.Pkg == "" || e.Scope == EdgeLiteral || e.Scope == EdgeManifest || IsStdlib(e.Import) || e.Pkg == e.Import {
			continue
		}
		if c.Resolve(e.Import) == nil {
			continue
		}
		addWitness(adj, witness, e.Pkg, e.Import, e)
	}
	var out []rawFinding
	for _, scc := range tarjan(adj) {
		if len(scc) < 2 || !c.sameUnit(scc) {
			continue
		}
		cycle, hops := shortestCycle(scc, adj, witness)
		out = append(out, rawFinding{RulePackageAcyclic, hops[0], fmt.Sprintf("package cycle: %s%s; via %s",
			strings.Join(cycle, " -> "), members(scc), describeHops(hops))})
	}
	return out
}

// sameUnit reports whether every package of pkgs (external test packages
// included) belongs to one unit.
func (c *Contract) sameUnit(pkgs []string) bool {
	var unit string
	for _, p := range pkgs {
		u := c.Resolve(strings.TrimSuffix(p, "_test"))
		if u == nil || (unit != "" && u.Path != unit) {
			return false
		}
		unit = u.Path
	}
	return true
}

func addWitness(adj map[string][]string, witness map[[2]string]Edge, a, b string, e Edge) {
	k := [2]string{a, b}
	w, ok := witness[k]
	if !ok {
		adj[a] = append(adj[a], b)
	}
	// Prefer a production edge, then the lexically first position, so the
	// reported witness is deterministic and points at the strongest edge.
	if !ok || (w.Scope != EdgeProd && e.Scope == EdgeProd) ||
		(w.Scope == e.Scope && (e.Pos.File < w.Pos.File || (e.Pos.File == w.Pos.File && e.Pos.Line < w.Pos.Line))) {
		witness[k] = e
	}
}

// shortestCycle returns the shortest cycle through the lexically smallest
// node of scc (closed: first node repeated at the end) and the witness edge
// of each hop.
func shortestCycle(scc []string, adj map[string][]string, witness map[[2]string]Edge) ([]string, []Edge) {
	slices.Sort(scc)
	in := map[string]bool{}
	for _, n := range scc {
		in[n] = true
	}
	start := scc[0]
	parent := map[string]string{}
	queue := []string{start}
	seen := map[string]bool{}
	var last string
	for len(queue) > 0 && last == "" {
		v := queue[0]
		queue = queue[1:]
		next := slices.Clone(adj[v])
		slices.Sort(next)
		for _, w := range next {
			if !in[w] {
				continue
			}
			if w == start {
				last = v
				break
			}
			if !seen[w] {
				seen[w] = true
				parent[w] = v
				queue = append(queue, w)
			}
		}
	}
	if last == "" { // unreachable for a strongly connected component; keep the report well-formed
		return append(slices.Clone(scc), start), []Edge{witness[[2]string{start, adj[start][0]}]}
	}
	path := []string{start}
	for v := last; v != start; v = parent[v] {
		path = append(path, v)
	}
	slices.Reverse(path[1:])
	path = append(path, start)
	hops := make([]Edge, 0, len(path)-1)
	for i := 0; i+1 < len(path); i++ {
		hops = append(hops, witness[[2]string{path[i], path[i+1]}])
	}
	return path, hops
}

func members(scc []string) string {
	if len(scc) <= 2 {
		return ""
	}
	return fmt.Sprintf(" (strongly connected: %s)", strings.Join(scc, ", "))
}

func describeHops(hops []Edge) string {
	parts := make([]string, len(hops))
	for i, h := range hops {
		test := ""
		if h.Scope == EdgeTest {
			test = " [test]"
		}
		parts[i] = fmt.Sprintf("%s %s imports %s%s", h.Pos, h.importer(), h.Import, test)
	}
	return strings.Join(parts, "; ")
}

func tarjan(adj map[string][]string) [][]string {
	nodes := make([]string, 0, len(adj))
	for n := range adj {
		nodes = append(nodes, n)
	}
	slices.Sort(nodes)
	index, low, onStack := map[string]int{}, map[string]int{}, map[string]bool{}
	var stack []string
	var out [][]string
	next := 0
	var visit func(string)
	visit = func(v string) {
		index[v], low[v] = next, next
		next++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range adj[v] {
			if _, seen := index[w]; !seen {
				visit(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] == index[v] {
			var scc []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				scc = append(scc, w)
				if w == v {
					break
				}
			}
			out = append(out, scc)
		}
	}
	for _, n := range nodes {
		if _, seen := index[n]; !seen {
			visit(n)
		}
	}
	return out
}

func (c *Contract) matchException(r rawFinding) *Exception {
	from := c.Resolve(r.edge.From)
	for i := range c.Exceptions {
		ex := &c.Exceptions[i]
		if ex.Rule != r.rule || from == nil || ex.From != from.Path || !hasPathPrefix(r.edge.Import, ex.To) {
			continue
		}
		if ex.Scope == ScopeAll || ex.Scope == r.edge.Scope {
			return ex
		}
	}
	return nil
}

func isExpired(reviewBy string, now time.Time) bool {
	d, err := time.Parse(time.DateOnly, reviewBy)
	if err != nil {
		return true
	}
	return now.UTC().After(d.Add(24*time.Hour - time.Nanosecond))
}
