package archcheck

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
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
			name := "`" + strings.TrimPrefix(u.Path, "github.com/krewire/krewire/") + "`"
			if l.Intra == IntraRanked {
				name += fmt.Sprintf(" (rank %d)", u.Rank)
			}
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
			strings.TrimPrefix(e.From, "github.com/krewire/krewire/"), e.To, e.Scope, e.Owner, e.ReviewBy, e.Tracking, e.Rationale)
	}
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
