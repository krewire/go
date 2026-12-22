package archcheck

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// WorkModules returns the repository-local module directories listed in
// root/go.work ("./x" entries; sibling "../x" entries belong to other
// repositories and are not returned).
func WorkModules(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		return nil, err
	}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	inUse := false
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "//")
		line = strings.TrimSpace(line)
		switch {
		case line == "use (":
			inUse = true
			continue
		case inUse && line == ")":
			inUse = false
			continue
		case strings.HasPrefix(line, "use "):
			line = strings.TrimSpace(strings.TrimPrefix(line, "use"))
		case !inUse:
			continue
		}
		if rest, ok := strings.CutPrefix(line, "./"); ok && rest != "" {
			out = append(out, filepath.ToSlash(rest))
		}
	}
	return out, sc.Err()
}

// CheckInventory reports ARCH-C001 findings: every go.work module must be a
// contract unit with the module path its go.mod declares, and every unit
// with a dir must exist and be listed in go.work.
func (c *Contract) CheckInventory(root string) ([]Finding, error) {
	mods, err := WorkModules(root)
	if err != nil {
		return nil, err
	}
	rule := c.Rule(RuleInventory)
	var out []Finding
	add := func(file, msg string) {
		out = append(out, Finding{Rule: RuleInventory, Severity: rule.Severity, Pos: Position{File: file},
			Message: msg, Remediation: rule.Remediation})
	}
	inWork := map[string]bool{}
	for _, m := range mods {
		inWork[m] = true
	}
	byDir := map[string]Unit{}
	for _, u := range c.CoreUnits() {
		byDir[u.Dir] = u
		if !inWork[u.Dir] {
			add(DefaultContractPath, fmt.Sprintf("unit %s (dir %s) is not listed in go.work", u.Path, u.Dir))
		}
	}
	for _, m := range mods {
		u, ok := byDir[m]
		if !ok {
			add("go.work", fmt.Sprintf("module ./%s is not declared in the architecture contract", m))
			continue
		}
		modPath, err := modulePath(filepath.Join(root, filepath.FromSlash(m), "go.mod"))
		if err != nil {
			add("go.work", fmt.Sprintf("module ./%s: %v", m, err))
			continue
		}
		if modPath != u.Path {
			add(m+"/go.mod", fmt.Sprintf("module path %s does not match contract unit %s", modPath, u.Path))
		}
	}
	SortFindings(out)
	return out, nil
}

func modulePath(gomod string) (string, error) {
	data, err := os.ReadFile(gomod)
	if err != nil {
		return "", fmt.Errorf("go.mod unreadable")
	}
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`), nil
		}
	}
	return "", fmt.Errorf("go.mod has no module directive")
}

// LayerTable renders the contract's layer membership as a Markdown table.
// docs/foundation/architecture.md embeds this output between
// <!-- archcontract:layers:begin --> and <!-- archcontract:layers:end -->,
// and a conformance test keeps the two identical.
func (c *Contract) LayerTable() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Generated from `%s` (contract version %s). Do not edit by hand.\n\n", DefaultContractPath, c.Version)
	b.WriteString("| Layer | Name | Intra-layer policy | Units |\n|---|---|---|---|\n")
	// Highest layer first, so "higher" reads as "above" in the rendered table.
	for i := len(c.Layers) - 1; i >= 0; i-- {
		l := c.Layers[i]
		var names []string
		if l.ID == 0 {
			names = append(names, "Go standard library")
		}
		for _, u := range c.Units {
			if u.Layer != l.ID {
				continue
			}
			name := "`" + strings.TrimPrefix(u.Path, "pkg.krewire.com/go/") + "`"
			if u.Source == "documentation" {
				name += " †"
			}
			names = append(names, name)
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s |\n", l.ID, l.Name, l.Intra, strings.Join(names, ", "))
	}
	b.WriteString("\n† placement taken from documentation; not verified against that repository's source.\n")
	return b.String()
}

// ExceptionTable renders the contract's exceptions as a Markdown table for
// docs/foundation/phase0/architecture-contract.md (markers
// <!-- archcontract:exceptions:begin --> / <!-- archcontract:exceptions:end -->).
func (c *Contract) ExceptionTable() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Generated from `%s` (contract version %s). Do not edit by hand.\n\n", DefaultContractPath, c.Version)
	b.WriteString("| ID | Rule | From | To | Scope | Owner | Review by | Tracking | Rationale |\n|---|---|---|---|---|---|---|---|---|\n")
	for _, e := range c.Exceptions {
		fmt.Fprintf(&b, "| %s | %s | `%s` | `%s` | %s | %s | %s | %s | %s |\n", e.ID, e.Rule,
			strings.TrimPrefix(e.From, "pkg.krewire.com/go/"), e.To, e.Scope, e.Owner, e.ReviewBy, e.Tracking, e.Rationale)
	}
	return b.String()
}

// DriverTable renders the official-driver registry as a Markdown table for
// docs/foundation/dependency-policy.md (markers
// <!-- archcontract:drivers:begin --> / <!-- archcontract:drivers:end -->).
func (c *Contract) DriverTable() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Generated from `%s` (contract version %s). Do not edit by hand.\n\n", DefaultContractPath, c.Version)
	if len(c.Drivers) == 0 {
		b.WriteString("The registry is empty: no third-party module is approved.\n")
		return b.String()
	}
	b.WriteString("| ID | Status | Module | Version | Integration target | Permitted importers | Owner | License | Review by | Tracking |\n|---|---|---|---|---|---|---|---|---|---|\n")
	for _, d := range c.Drivers {
		imps := make([]string, len(d.Importers))
		for i, p := range d.Importers {
			imps[i] = "`" + strings.TrimPrefix(p, "pkg.krewire.com/go/") + "`"
		}
		fmt.Fprintf(&b, "| %s | %s | `%s` | %s | %s | %s | %s | %s | %s | %s |\n", d.ID, d.Status, d.Module, d.Version,
			d.IntegrationTarget, strings.Join(imps, ", "), d.Owner, d.License, d.ReviewBy, d.Tracking)
	}
	b.WriteString("\nOnly `approved` records permit imports. The full record (canonical source, maintenance and security review, transitive closure, rationale, maintainer) is in the contract.\n")
	return b.String()
}

// SyncBlock replaces the text between "<!-- archcontract:<name>:begin -->" and
// "<!-- archcontract:<name>:end -->" in doc with body, reporting whether the
// markers exist.
func SyncBlock(doc, name, body string) (string, bool) {
	begin, end := "<!-- archcontract:"+name+":begin -->", "<!-- archcontract:"+name+":end -->"
	i, j := strings.Index(doc, begin), strings.Index(doc, end)
	if i < 0 || j < i {
		return doc, false
	}
	return doc[:i+len(begin)] + "\n" + body + doc[j:], true
}

// Require is one requirement of a go.mod file.
type Require struct {
	Module   string
	Version  string
	Indirect bool
	Line     int
}

// ParseRequires returns the require directives of a go.mod file (single-line
// and block form) with their line numbers. Tool, replace, and exclude
// directives are not requirements and are skipped.
func ParseRequires(data []byte) []Require {
	var out []Require
	inBlock := false
	for i, raw := range strings.Split(string(data), "\n") {
		line, comment, _ := strings.Cut(raw, "//")
		line = strings.TrimSpace(line)
		switch {
		case !inBlock && (line == "require (" || line == "require("):
			inBlock = true
			continue
		case inBlock && line == ")":
			inBlock = false
			continue
		case !inBlock && strings.HasPrefix(line, "require "):
			line = strings.TrimSpace(strings.TrimPrefix(line, "require "))
		case !inBlock:
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		out = append(out, Require{Module: strings.Trim(f[0], `"`), Version: f[1],
			Indirect: strings.TrimSpace(comment) == "indirect" || strings.HasPrefix(strings.TrimSpace(comment), "indirect;"), Line: i + 1})
	}
	return out
}

// ReadRequires returns the go.mod requirements of unit u as manifest edges
// (ARCH-P002). A unit without a go.mod contributes none; CheckInventory
// reports that separately.
func ReadRequires(root string, u Unit) ([]Edge, error) {
	if u.Dir == "" {
		return nil, nil
	}
	rel := u.Dir + "/go.mod"
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Edge
	for _, r := range ParseRequires(data) {
		out = append(out, Edge{From: u.Path, Import: r.Module, Scope: EdgeManifest, Version: r.Version, Indirect: r.Indirect,
			Pos: Position{File: rel, Line: r.Line, Col: 1}})
	}
	return out, nil
}

// ManifestDigest hashes go.work, go.work.sum, and every go.mod and go.sum of
// the workspace modules, so a committed dependency inventory can be checked
// for staleness without network access.
func ManifestDigest(root string) (string, error) {
	mods, err := WorkModules(root)
	if err != nil {
		return "", err
	}
	files := []string{"go.work", "go.work.sum"}
	for _, m := range mods {
		files = append(files, m+"/go.mod", m+"/go.sum")
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s %d\n", f, len(data))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
