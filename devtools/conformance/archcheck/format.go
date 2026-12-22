package archcheck

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// WriteText prints findings in file:line:col form with rule ID, target, and
// remediation. Excepted findings are listed after blocking ones so existing
// violations stay visible without failing the gate.
func (r *Report) WriteText(w io.Writer) error {
	for _, pass := range []func(Finding) bool{
		func(f Finding) bool { return f.Severity == "error" },
		func(f Finding) bool { return f.Severity == "warning" },
		func(f Finding) bool { return f.Severity == "excepted" },
	} {
		for _, f := range r.Findings {
			if !pass(f) {
				continue
			}
			fmt.Fprintf(w, "%s: %s [%s] %s\n", f.Pos, f.Rule, f.Severity, f.Message)
			if f.Exception != "" {
				fmt.Fprintf(w, "    exception: %s (owner %s)\n", f.Exception, f.Owner)
			}
			if f.Severity != "excepted" && f.Remediation != "" {
				fmt.Fprintf(w, "    fix: %s\n", f.Remediation)
			}
		}
	}
	if counts := r.RuleCounts(); len(counts) > 0 {
		fmt.Fprintf(w, "archcheck: by rule: %s\n", counts)
	}
	_, err := fmt.Fprintf(w, "archcheck: contract %s, %s scan, %d files (%d parsed), %d edges: %d blocking, %d warnings, %d excepted\n",
		r.ContractVersion, r.Mode, r.Files, r.Parsed, r.Edges, r.Blocking, r.Warnings, r.Excepted)
	if r.Fallback != "" {
		fmt.Fprintf(w, "archcheck: incremental cache not used (%s); full scan performed\n", r.Fallback)
	}
	return err
}

// RuleCounts summarizes non-excepted findings per rule, for example
// "ARCH-L001=2 ARCH-P001=1", in rule order.
func (r *Report) RuleCounts() string {
	n := map[string]int{}
	for _, f := range r.Findings {
		if f.Severity != "excepted" {
			n[f.Rule]++
		}
	}
	var parts []string
	for _, id := range slices.Sorted(maps.Keys(n)) {
		parts = append(parts, fmt.Sprintf("%s=%d", id, n[id]))
	}
	return strings.Join(parts, " ")
}

// WriteJSON prints the report as indented JSON (schema ReportSchema).
func (r *Report) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
