// Package archcheck holds the machine-readable architecture contract of the
// Krewire ecosystem and the validators that check a dependency graph against
// it (krewire/krewire#161, #166; dependency policy krewire/krewire#1, #2, #5).
//
// The contract file (internal/devtools/conformance/architecture.json) is the single
// source of layers, units, rules, forbidden edges, the official-driver
// registry, and exceptions. This package owns the semantics of each stable
// rule ID; it never carries its own layer table.
//
// The normative policy is docs/foundation/dependency-policy.md: governed
// units import the standard library, first-party units in the same or a
// lower layer (never a higher one), and approved official drivers from the
// packages the driver record names; the package graph and the unit graph,
// test imports included, stay acyclic.
package archcheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Schema is the contract format this package understands.
const Schema = "krewire.architecture/v1"

// DefaultContractPath is the contract location relative to the core
// repository root.
const DefaultContractPath = "internal/devtools/conformance/architecture.json"

// Stable rule IDs. Their meaning is documented in
// docs/foundation/phase0/architecture-contract.md and never changes; a new
// meaning needs a new ID.
const (
	RuleDownward          = "ARCH-L001" // no edge points to a higher layer (upward dependency)
	RulePeerIsolation     = "ARCH-L002" // no edges between peers of an isolated layer
	RuleAcyclic           = "ARCH-L003" // the unit (module) graph has no cycles, test imports included
	RuleForbiddenEdge     = "ARCH-L004" // explicitly prohibited edges
	RuleFoundationLiteral = "ARCH-L005" // foundation-layer units name no higher unit in string literals
	RulePackageAcyclic    = "ARCH-L006" // the package graph has no cycles, test imports included
	RulePortAdapter       = "ARCH-P001" // governed units import only stdlib, first-party units, and approved drivers
	RuleManifest          = "ARCH-P002" // governed go.mod files require only first-party modules and approved driver closures
	RuleInventory         = "ARCH-C001" // go.work modules and contract core units agree
	RuleOrphanCode        = "ARCH-W001" // no Go files outside workspace modules
	RuleExceptionExpired  = "ARCH-X001" // an exception or driver record is past its review date
	RuleExceptionStale    = "ARCH-X002" // an exception or approved driver matches nothing
)

// knownRules lists every rule this package implements. The contract must
// declare exactly this set, so a rule cannot be dropped silently.
var knownRules = []string{RuleDownward, RulePeerIsolation, RuleAcyclic, RuleForbiddenEdge,
	RuleFoundationLiteral, RulePackageAcyclic, RulePortAdapter, RuleManifest, RuleInventory, RuleOrphanCode,
	RuleExceptionExpired, RuleExceptionStale}

// Intra-layer policies. The former "ranked" policy (same-layer edges only
// toward a lower rank) is obsolete: krewire/krewire#1 replaced it with
// controlled same-layer interoperability, so contracts that still use it are
// rejected instead of being silently reinterpreted.
const (
	IntraAcyclic  = "acyclic"  // same-layer edges are allowed if the graph stays acyclic
	IntraIsolated = "isolated" // same-layer edges between different units are prohibited (product/platform peers)
)

// intraObsolete maps retired intra-layer policies to the reason they were retired.
var intraObsolete = map[string]string{
	"ranked": "obsolete since contract 2.0.0: same-layer imports are allowed when acyclic (krewire/krewire#1); use acyclic",
}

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

// Driver record statuses. Only an approved record permits imports; a
// proposed record documents a candidate whose provenance or approval is still
// open, and a rejected record documents a candidate that does not qualify.
const (
	DriverApproved = "approved"
	DriverProposed = "proposed"
	DriverRejected = "rejected"
)

// Contract is the decoded architecture contract.
type Contract struct {
	Schema         string          `json:"schema"`
	Version        string          `json:"version"`
	Layers         []Layer         `json:"layers"`
	Units          []Unit          `json:"units"`
	Rules          []Rule          `json:"rules"`
	ForbiddenEdges []ForbiddenEdge `json:"forbiddenEdges"`
	Drivers        []Driver        `json:"drivers"`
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

// Driver is one record of the official-driver exception registry
// (docs/foundation/dependency-policy.md, "Official-driver exception"). An
// approved record lets exactly the Importers packages (and their tests)
// import the listed Packages of Module, and lets the importers' go.mod files
// require Module at Version plus the Closure modules at their exact versions.
// Nothing else is permitted by a driver record.
type Driver struct {
	ID                string   `json:"id"`     // DRV-NNN
	Status            string   `json:"status"` // approved, proposed, rejected
	Module            string   `json:"module"`
	Version           string   `json:"version"`   // exact version required in go.mod
	Packages          []string `json:"packages"`  // import paths (path-element prefixes) the importers may import
	Importers         []string `json:"importers"` // exact first-party package paths allowed to import Packages
	IntegrationTarget string   `json:"integrationTarget"`
	CanonicalSource   string   `json:"canonicalSource"`
	Owner             string   `json:"owner"`
	License           string   `json:"license"`
	MaintenanceReview string   `json:"maintenanceReview"`
	SecurityReview    string   `json:"securityReview"`
	Closure           []string `json:"closure"` // module@version entries the driver requires transitively
	Rationale         string   `json:"rationale"`
	Maintainer        string   `json:"maintainer"`
	ReviewedOn        string   `json:"reviewedOn"` // YYYY-MM-DD
	ReviewBy          string   `json:"reviewBy"`   // YYYY-MM-DD, inclusive
	Tracking          string   `json:"tracking"`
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
	drvIDRe   = regexp.MustCompile(`^DRV-[0-9]{3}$`)
	modVerRe  = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.\-]+)?(\+incompatible)?$`)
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
		if why, ok := intraObsolete[l.Intra]; ok {
			bad("layer %d: intra %q is %s", l.ID, l.Intra, why)
		} else if !slices.Contains([]string{IntraAcyclic, IntraIsolated}, l.Intra) {
			bad("layer %d: intra %q is not acyclic|isolated", l.ID, l.Intra)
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
	c.validateDrivers(units, bad)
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

// validateDrivers checks the official-driver registry. Every record needs
// every documented field; an approved record may not carry an unverified
// placeholder in any field, so approval cannot outrun verification.
func (c *Contract) validateDrivers(units map[string]bool, bad func(string, ...any)) {
	seen := map[string]bool{}
	mods := map[string]bool{}
	for _, d := range c.Drivers {
		if !drvIDRe.MatchString(d.ID) || seen[d.ID] {
			bad("driver %q: malformed or duplicate ID", d.ID)
		}
		seen[d.ID] = true
		if !slices.Contains([]string{DriverApproved, DriverProposed, DriverRejected}, d.Status) {
			bad("driver %s: status %q is not approved|proposed|rejected", d.ID, d.Status)
		}
		if !boundedRe.MatchString(d.Module) || IsStdlib(d.Module) || c.Resolve(d.Module) != nil {
			bad("driver %s: module %q must be a third-party module path", d.ID, d.Module)
		}
		if mods[d.Module] {
			bad("driver %s: module %s already has a record", d.ID, d.Module)
		}
		mods[d.Module] = true
		if !modVerRe.MatchString(d.Version) {
			bad("driver %s: version %q is not an exact module version", d.ID, d.Version)
		}
		if len(d.Packages) == 0 || len(d.Importers) == 0 {
			bad("driver %s: packages and importers are required", d.ID)
		}
		for _, p := range d.Packages {
			if !hasPathPrefix(p, d.Module) {
				bad("driver %s: package %q is not inside module %s", d.ID, p, d.Module)
			}
		}
		for _, imp := range d.Importers {
			u := c.Resolve(imp)
			if u == nil || !units[u.Path] || u.Kind != KindCore {
				bad("driver %s: importer %q is not a package of a governed unit", d.ID, imp)
			}
		}
		for _, cl := range d.Closure {
			m, v, ok := strings.Cut(cl, "@")
			if !ok || !boundedRe.MatchString(m) || !modVerRe.MatchString(v) {
				bad("driver %s: closure entry %q is not module@version", d.ID, cl)
			}
		}
		fields := map[string]string{"integrationTarget": d.IntegrationTarget, "canonicalSource": d.CanonicalSource,
			"owner": d.Owner, "license": d.License, "maintenanceReview": d.MaintenanceReview,
			"securityReview": d.SecurityReview, "rationale": d.Rationale, "maintainer": d.Maintainer, "tracking": d.Tracking}
		for _, k := range slices.Sorted(maps.Keys(fields)) {
			v := strings.TrimSpace(fields[k])
			if v == "" {
				bad("driver %s: %s is required", d.ID, k)
			}
			if d.Status == DriverApproved && strings.Contains(strings.ToLower(v), "unverified") {
				bad("driver %s: approved record has an unverified %s", d.ID, k)
			}
		}
		for k, v := range map[string]string{"reviewedOn": d.ReviewedOn, "reviewBy": d.ReviewBy} {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				bad("driver %s: %s %q is not YYYY-MM-DD", d.ID, k, v)
			}
		}
	}
}

// DriverFor returns the driver record whose module contains importPath, or nil.
func (c *Contract) DriverFor(importPath string) *Driver {
	for i := range c.Drivers {
		if hasPathPrefix(importPath, c.Drivers[i].Module) {
			return &c.Drivers[i]
		}
	}
	return nil
}

// FoundationLayer is the lowest declared non-stdlib layer. Its units may not
// name a higher unit even in string literals (ARCH-L005).
func (c *Contract) FoundationLayer() int {
	f := -1
	for _, l := range c.Layers {
		if l.ID > 0 && (f < 0 || l.ID < f) {
			f = l.ID
		}
	}
	return f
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

// IsStdlib reports whether an import path belongs to the Go standard
// library. A path qualifies only if its first element has no dot (Go's own
// rule for module paths) and, when GOROOT can be located, the package
// directory exists under GOROOT/src, so a dotless non-standard path is not
// mistaken for the standard library. "C" (cgo) counts as standard.
func IsStdlib(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	if p == "" || strings.Contains(first, ".") {
		return false
	}
	if p == "C" {
		return true
	}
	src := gorootSrc()
	if src == "" {
		return true
	}
	stdCache.Lock()
	defer stdCache.Unlock()
	if v, ok := stdCache.m[p]; ok {
		return v
	}
	fi, err := os.Stat(filepath.Join(src, filepath.FromSlash(p)))
	v := err == nil && fi.IsDir()
	stdCache.m[p] = v
	return v
}

var stdCache = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// gorootSrc locates GOROOT/src: $GOROOT, then `go env GOROOT`. It returns
// "" when neither is available, in which case IsStdlib falls back to the
// first-element rule.
var gorootSrc = sync.OnceValue(func() string {
	root := os.Getenv("GOROOT")
	if root == "" {
		if out, err := exec.Command("go", "env", "GOROOT").Output(); err == nil {
			root = strings.TrimSpace(string(out))
		}
	}
	if root == "" {
		return ""
	}
	src := filepath.Join(root, "src")
	if fi, err := os.Stat(filepath.Join(src, "fmt")); err != nil || !fi.IsDir() {
		return ""
	}
	return src
})
