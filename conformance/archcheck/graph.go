package archcheck

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Edge scopes. A literal edge is a string literal that names an import path;
// it is checked only by ARCH-L005.
const (
	EdgeProd    = "prod"
	EdgeTest    = "test"
	EdgeLiteral = "literal"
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

// Edge is one dependency from a unit to an import path.
type Edge struct {
	From   string   `json:"from"` // unit path
	Import string   `json:"import"`
	Scope  string   `json:"scope"` // EdgeProd, EdgeTest, EdgeLiteral
	Pos    Position `json:"pos"`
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
	From        string   `json:"from,omitempty"`
	Target      string   `json:"target,omitempty"`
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
	var raw []rawFinding
	for _, e := range g.Edges {
		raw = append(raw, c.checkEdge(e)...)
	}
	raw = append(raw, c.checkCycles(g)...)

	used := map[string]bool{}
	expired := map[string]bool{}
	var out []Finding
	for _, r := range raw {
		rule := c.Rule(r.rule)
		f := Finding{Rule: r.rule, Severity: rule.Severity, Pos: r.edge.Pos, From: r.edge.From,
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
	SortFindings(out)
	return out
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

func (c *Contract) checkEdge(e Edge) []rawFinding {
	if IsStdlib(e.Import) {
		return nil
	}
	from := c.Resolve(e.From)
	if from == nil {
		return []rawFinding{{RulePortAdapter, e, fmt.Sprintf("%s is not a unit declared in the contract", e.From)}}
	}
	to := c.Resolve(e.Import)
	if to != nil && to.Path == from.Path {
		return nil
	}
	if e.Scope == EdgeLiteral {
		if c.literalAllowed(from, to, e.Import) {
			return nil
		}
		return []rawFinding{{RuleFoundationLiteral, e, fmt.Sprintf("%s (layer %d) names %q, which is not below it", from.Path, from.Layer, e.Import)}}
	}
	var out []rawFinding
	for _, fe := range c.ForbiddenEdges {
		if fe.From == from.Path && hasPathPrefix(e.Import, fe.To) {
			out = append(out, rawFinding{RuleForbiddenEdge, e, fmt.Sprintf("%s must not import %s: %s", from.Path, fe.To, fe.Rationale)})
		}
	}
	if to != nil {
		switch {
		case to.Layer > from.Layer:
			out = append(out, rawFinding{RuleDownward, e, fmt.Sprintf("upward edge: %s (layer %d) imports %s (layer %d)", from.Path, from.Layer, to.Path, to.Layer)})
		case to.Layer == from.Layer:
			l, _ := c.Layer(from.Layer)
			switch l.Intra {
			case IntraRanked:
				if to.Rank >= from.Rank {
					out = append(out, rawFinding{RuleDownward, e, fmt.Sprintf("rank edge: %s (rank %d) imports %s (rank %d) in ranked layer %d", from.Path, from.Rank, to.Path, to.Rank, l.ID)})
				}
			case IntraIsolated:
				out = append(out, rawFinding{RulePeerIsolation, e, fmt.Sprintf("peer edge: %s and %s are isolated peers in layer %d", from.Path, to.Path, l.ID)})
			}
		}
	}
	if from.Kind == KindCore && (to == nil || to.Kind != KindCore) {
		what := "third-party module"
		if to != nil {
			what = to.Kind + " unit " + to.Path
		}
		out = append(out, rawFinding{RulePortAdapter, e, fmt.Sprintf("core unit %s imports %s (%s)", from.Path, e.Import, what)})
	}
	return out
}

// literalAllowed: a ranked-layer unit may name only units strictly below it.
// Units outside ranked layers are not checked.
func (c *Contract) literalAllowed(from, to *Unit, lit string) bool {
	l, _ := c.Layer(from.Layer)
	if l.Intra != IntraRanked {
		return true
	}
	if to == nil {
		return !strings.HasPrefix(lit, "github.com/krewire/")
	}
	return to.Layer < from.Layer || (to.Layer == from.Layer && to.Rank < from.Rank)
}

// checkCycles reports each strongly connected component of the unit graph
// (prod and test edges) with more than one unit.
func (c *Contract) checkCycles(g *Graph) []rawFinding {
	adj := map[string][]string{}
	witness := map[[2]string]Edge{}
	for _, e := range g.Edges {
		if e.Scope == EdgeLiteral || IsStdlib(e.Import) {
			continue
		}
		from, to := c.Resolve(e.From), c.Resolve(e.Import)
		if from == nil || to == nil || from.Path == to.Path {
			continue
		}
		k := [2]string{from.Path, to.Path}
		if _, ok := witness[k]; !ok {
			witness[k] = e
			adj[from.Path] = append(adj[from.Path], to.Path)
		}
	}
	var out []rawFinding
	for _, scc := range tarjan(adj) {
		if len(scc) < 2 {
			continue
		}
		slices.Sort(scc)
		var e Edge
		for _, a := range scc {
			for _, b := range scc {
				if w, ok := witness[[2]string{a, b}]; ok && e.From == "" {
					e = w
				}
			}
		}
		out = append(out, rawFinding{RuleAcyclic, e, "dependency cycle between units: " + strings.Join(scc, ", ")})
	}
	return out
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
