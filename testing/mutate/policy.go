package mutate

import "fmt"

// Policy is the mutation score policy (contracts.md, MS-1..MS-5). It is the
// single source of truth for the thresholds quoted in docs and CI.
type Policy struct {
	// Min is the gate: a package below its minimum score fails.
	Min map[string]float64
	// Default applies to packages not listed in Min (0 disables the gate).
	Default float64
	// WarnDrop and FailDrop are score drops against a baseline report, in
	// score units (0.02 = two percentage points), that warn or fail a PR.
	WarnDrop, FailDrop float64
}

// Target is the verification target for the gated packages (#181); the gate
// itself (Policy.Min) is lower so the target leaves headroom.
const Target = 0.85

// DefaultPolicy gates the security and data-model packages at 80%.
var DefaultPolicy = Policy{
	Min: map[string]float64{
		"github.com/krewire/krewire/sec":   0.80,
		"github.com/krewire/krewire/model": 0.80,
	},
	WarnDrop: 0.02,
	FailDrop: 0.05,
}

// MinFor returns the minimum score for pkg.
func (p Policy) MinFor(pkg string) float64 {
	if m, ok := p.Min[pkg]; ok {
		return m
	}
	return p.Default
}

// Verdict is the gate decision for one report.
type Verdict struct {
	Package  string  `json:"package"`
	Score    float64 `json:"score"`
	Min      float64 `json:"min"`
	Baseline float64 `json:"baseline,omitempty"` // previous score; 0 when none
	Drop     float64 `json:"drop,omitempty"`
	Fail     bool    `json:"fail"`
	Warn     bool    `json:"warn"`
	Reason   string  `json:"reason,omitempty"`
}

// Judge applies the policy to rep; baseline is the previous score of the same
// package (negative when unknown). A report without scored mutants passes.
func (p Policy) Judge(rep *Report, baseline float64) Verdict {
	v := Verdict{Package: rep.Package, Score: rep.Score, Min: p.MinFor(rep.Package)}
	if rep.Killed+rep.Survived == 0 {
		v.Reason = "no scored mutants in scope"
		return v
	}
	if baseline >= 0 {
		v.Baseline = baseline
		v.Drop = baseline - rep.Score
	}
	switch {
	case rep.Score < v.Min:
		v.Fail, v.Reason = true, fmt.Sprintf("score %.1f%% is below the %.0f%% minimum", 100*rep.Score, 100*v.Min)
	case baseline >= 0 && p.FailDrop > 0 && v.Drop >= p.FailDrop:
		v.Fail, v.Reason = true, fmt.Sprintf("score dropped %.1f points (fail at %.0f)", 100*v.Drop, 100*p.FailDrop)
	case baseline >= 0 && p.WarnDrop > 0 && v.Drop >= p.WarnDrop:
		v.Warn, v.Reason = true, fmt.Sprintf("score dropped %.1f points (warn at %.0f)", 100*v.Drop, 100*p.WarnDrop)
	}
	return v
}
