// Package archcheck holds the machine-readable architecture contract of the
// Krewire ecosystem and the validators that check a dependency graph against
// it (krewire/krewire#161, #166).
//
// The contract file (conformance/architecture.json) is the single source of
// layers, units, rules, forbidden edges, and exceptions. This package owns the
// semantics of each stable rule ID; it never carries its own layer table.
package archcheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Schema is the contract format this package understands.
const Schema = "krewire.architecture/v1"

// DefaultContractPath is the contract location relative to the core
// repository root.
const DefaultContractPath = "devtools/conformance/architecture.json"

// Stable rule IDs. Their meaning is documented in
// docs/foundation/phase0/architecture-contract.md and never changes; a new
// meaning needs a new ID.
const (
	RuleDownward          = "ARCH-L001" // edges point to a lower layer, or a lower rank in a ranked layer
	RulePeerIsolation     = "ARCH-L002" // no edges between peers of an isolated layer
	RuleAcyclic           = "ARCH-L003" // the unit graph has no cycles
	RuleForbiddenEdge     = "ARCH-L004" // explicitly prohibited edges
	RuleFoundationLiteral = "ARCH-L005" // ranked-layer units name no higher unit in string literals
	RulePortAdapter       = "ARCH-P001" // core units import only the standard library and core units
	RuleInventory         = "ARCH-C001" // go.work modules and contract core units agree
	RuleOrphanCode        = "ARCH-W001" // no Go files outside workspace modules
	RuleExceptionExpired  = "ARCH-X001" // an exception is past its review date
	RuleExceptionStale    = "ARCH-X002" // an exception matches no finding
)

// knownRules lists every rule this package implements. The contract must
// declare exactly this set, so a rule cannot be dropped silently.
var knownRules = []string{RuleDownward, RulePeerIsolation, RuleAcyclic, RuleForbiddenEdge,
	RuleFoundationLiteral, RulePortAdapter, RuleInventory, RuleOrphanCode, RuleExceptionExpired, RuleExceptionStale}

// Intra-layer policies.
const (
	IntraRanked   = "ranked"   // same-layer edges must point to a strictly lower rank
	IntraAcyclic  = "acyclic"  // same-layer edges are allowed if the graph stays acyclic
	IntraIsolated = "isolated" // same-layer edges between different units are prohibited
)

// Unit kinds. Only KindCore is subject to ARCH-P001.
const (
	KindCore     = "core"
	KindAdapter  = "adapter"
	KindLibrary  = "library"
	KindTool     = "tool"
	KindPlatform = "platform"
	KindPortal   = "portal"
)

// Exception scopes.
const (
	ScopeProd = "prod"
	ScopeTest = "test"
	ScopeAll  = "all"
)

// Contract is the decoded architecture contract.
type Contract struct {
	Schema         string          `json:"schema"`
	Version        string          `json:"version"`
	Layers         []Layer         `json:"layers"`
	Units          []Unit          `json:"units"`
	Rules          []Rule          `json:"rules"`
	ForbiddenEdges []ForbiddenEdge `json:"forbiddenEdges"`
	Exceptions     []Exception     `json:"exceptions"`
}

// Layer is one level of the pyramid.
type Layer struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Intra string `json:"intra"`
}

// Unit is a module (or repository prefix) assigned to a layer.
type Unit struct {
	Path   string `json:"path"`
	Dir    string `json:"dir,omitempty"` // repository-relative directory; empty for external units
	Layer  int    `json:"layer"`
	Rank   int    `json:"rank,omitempty"`
	Kind   string `json:"kind"`
	Source string `json:"source"` // "go.work" (verified on disk) or "documentation"
}

// Rule declares one rule ID with its severity and remediation text.
type Rule struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Severity    string `json:"severity"` // "error" or "warning"
	Remediation string `json:"remediation"`
}

// ForbiddenEdge prohibits imports from a unit into a path prefix.
type ForbiddenEdge struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Rationale string `json:"rationale"`
}

// Exception suspends one rule for one bounded edge until ReviewBy.
type Exception struct {
	ID        string `json:"id"`
	Rule      string `json:"rule"`
	From      string `json:"from"`
	To        string `json:"to"`
	Scope     string `json:"scope"`
	Owner     string `json:"owner"`
	Rationale string `json:"rationale"`
	ReviewBy  string `json:"reviewBy"` // YYYY-MM-DD, inclusive
	Tracking  string `json:"tracking"`
}

// ErrContract wraps every contract decoding and validation failure.
var ErrContract = errors.New("archcheck: invalid contract")

var (
	ruleIDRe  = regexp.MustCompile(`^ARCH-[A-Z][0-9]{3}$`)
	excIDRe   = regexp.MustCompile(`^EXC-[0-9]{3}$`)
	semverRe  = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	boundedRe = regexp.MustCompile(`^[a-z0-9.\-]+\.[a-z]+(/[A-Za-z0-9._~\-]+)+$`)
)

// LoadContract reads and validates the contract at path.
func LoadContract(path string) (*Contract, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContract, err)
	}
	return ParseContract(data)
}

// ParseContract decodes data strictly (unknown fields are errors) and
// validates it.
func ParseContract(data []byte) (*Contract, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Contract
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrContract, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate checks internal consistency. It reports every problem at once.
func (c *Contract) Validate() error {
	var errs []string
	bad := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	if c.Schema != Schema {
		bad("schema %q, want %q", c.Schema, Schema)
	}
	if !semverRe.MatchString(c.Version) {
		bad("version %q is not MAJOR.MINOR.PATCH", c.Version)
	}
	layers := map[int]Layer{}
	for _, l := range c.Layers {
		if _, dup := layers[l.ID]; dup {
			bad("layer %d declared twice", l.ID)
		}
		if !slices.Contains([]string{IntraRanked, IntraAcyclic, IntraIsolated}, l.Intra) {
			bad("layer %d: intra %q is not ranked|acyclic|isolated", l.ID, l.Intra)
		}
		layers[l.ID] = l
	}
	units := map[string]bool{}
	for _, u := range c.Units {
		if units[u.Path] {
			bad("unit %s declared twice", u.Path)
		}
		units[u.Path] = true
		if _, ok := layers[u.Layer]; !ok || u.Layer == 0 {
			bad("unit %s: layer %d is not a declared non-stdlib layer", u.Path, u.Layer)
		}
		if !slices.Contains([]string{KindCore, KindAdapter, KindLibrary, KindTool, KindPlatform, KindPortal}, u.Kind) {
			bad("unit %s: unknown kind %q", u.Path, u.Kind)
		}
		if u.Kind == KindCore && u.Dir == "" {
			bad("unit %s: core units need dir", u.Path)
		}
		if u.Source != "go.work" && u.Source != "documentation" {
			bad("unit %s: source %q is not go.work|documentation", u.Path, u.Source)
		}
	}
	declared := map[string]bool{}
	for _, r := range c.Rules {
		if !ruleIDRe.MatchString(r.ID) || declared[r.ID] {
			bad("rule %q: malformed or duplicate ID", r.ID)
		}
		declared[r.ID] = true
		if r.Severity != "error" && r.Severity != "warning" {
			bad("rule %s: severity %q", r.ID, r.Severity)
		}
		if strings.TrimSpace(r.Remediation) == "" {
			bad("rule %s: remediation is required", r.ID)
		}
	}
	for _, id := range knownRules {
		if !declared[id] {
			bad("rule %s is implemented but not declared", id)
		}
	}
	for id := range declared {
		if !slices.Contains(knownRules, id) {
			bad("rule %s is declared but not implemented", id)
		}
	}
	for _, f := range c.ForbiddenEdges {
		if !units[f.From] || f.To == "" || strings.TrimSpace(f.Rationale) == "" {
			bad("forbidden edge %s -> %s: needs a declared from unit, a target, and a rationale", f.From, f.To)
		}
	}
	seen := map[string]bool{}
	for _, e := range c.Exceptions {
		if !excIDRe.MatchString(e.ID) || seen[e.ID] {
			bad("exception %q: malformed or duplicate ID", e.ID)
		}
		seen[e.ID] = true
		if !declared[e.Rule] || e.Rule == RuleExceptionExpired || e.Rule == RuleExceptionStale {
			bad("exception %s: rule %q cannot be excepted", e.ID, e.Rule)
		}
		if !units[e.From] {
			bad("exception %s: from %q is not a declared unit", e.ID, e.From)
		}
		if !boundedRe.MatchString(e.To) {
			bad("exception %s: to %q must be a bounded import path prefix (no wildcards)", e.ID, e.To)
		}
		if e.Scope != ScopeProd && e.Scope != ScopeTest && e.Scope != ScopeAll {
			bad("exception %s: scope %q is not prod|test|all", e.ID, e.Scope)
		}
		if strings.TrimSpace(e.Owner) == "" || strings.TrimSpace(e.Rationale) == "" || strings.TrimSpace(e.Tracking) == "" {
			bad("exception %s: owner, rationale and tracking are required", e.ID)
		}
		if _, err := time.Parse(time.DateOnly, e.ReviewBy); err != nil {
			bad("exception %s: reviewBy %q is not YYYY-MM-DD", e.ID, e.ReviewBy)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w:\n  %s", ErrContract, strings.Join(errs, "\n  "))
	}
	return nil
}

// Layer returns the layer with id.
func (c *Contract) Layer(id int) (Layer, bool) {
	for _, l := range c.Layers {
		if l.ID == id {
			return l, true
		}
	}
	return Layer{}, false
}

// Rule returns the declared rule with id.
func (c *Contract) Rule(id string) Rule {
	for _, r := range c.Rules {
		if r.ID == id {
			return r
		}
	}
	return Rule{ID: id, Severity: "error"}
}

// Resolve maps an import path to the unit with the longest matching path
// prefix (on a path-element boundary), or nil.
func (c *Contract) Resolve(importPath string) *Unit {
	var best *Unit
	for i := range c.Units {
		u := &c.Units[i]
		if hasPathPrefix(importPath, u.Path) && (best == nil || len(u.Path) > len(best.Path)) {
			best = u
		}
	}
	return best
}

// CoreUnits returns the units with a repository directory, in contract order.
func (c *Contract) CoreUnits() []Unit {
	var out []Unit
	for _, u := range c.Units {
		if u.Dir != "" {
			out = append(out, u)
		}
	}
	return out
}

func hasPathPrefix(p, prefix string) bool {
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

// IsStdlib reports whether an import path belongs to the standard library:
// its first element has no dot.
func IsStdlib(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return !strings.Contains(first, ".")
}
