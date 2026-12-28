package mutate

import "fmt"

// Pruning reasons. Each rule removes mutants whose outcome is already known
// or implied by another mutant, so evaluating them adds cost but no signal.
const (
	// PruneDeadCode: the mutant sits in a branch guarded by a constant
	// condition; the compiler eliminates it, so the mutant is equivalent.
	PruneDeadCode = "dead-code"
	// PruneIdentity: x+0 ≡ x-0 and x*1 ≡ x/1; the swap is equivalent.
	PruneIdentity = "algebraic-identity"
	// PruneSubsumed: the relational mutant is subsumed by the sufficient
	// ROR subset (Kaminski, Ammann & Offutt, "Better predicate testing",
	// AST 2011): any test that kills the kept mutants of the site also kills
	// this one when the predicate is evaluated once per test.
	PruneSubsumed = "ror-subsumed"
	// PruneDuplicate: an identical rewrite was already generated.
	PruneDuplicate = "duplicate"
)

// PruneRules lists the rules in the order they are applied.
var PruneRules = []string{PruneDeadCode, PruneIdentity, PruneDuplicate, PruneSubsumed}

// sufficientROR maps a comparison operator with ordered operands to the
// replacements kept for it (the Kaminski et al. subset). Comparable but
// unordered operands (== and != only) keep all three of their mutants: the
// subsumption of the negation by true/false assumes one evaluation per test,
// and the full-run validation of sec found that assumption broken for 3 of
// 76 such sites (docs/foundation/testing-verification.md).
var sufficientROR = map[string][]string{
	"<":  {"<=", "!=", "false"},
	"<=": {"<", "==", "true"},
	">":  {">=", "!=", "false"},
	">=": {">", "==", "true"},
	"==": {"<=", ">=", "false"},
	"!=": {"<", ">", "true"},
}

// Prune marks redundant and equivalent mutants in place (Mutant.Pruned and
// StatusPruned) and returns how many each rule removed.
func Prune(ms []Mutant) map[string]int {
	counts := map[string]int{}
	seen := map[string]bool{}
	mark := func(m *Mutant, why string) {
		m.Pruned, m.Status = why, StatusPruned
		counts[why]++
	}
	for i := range ms {
		m := &ms[i]
		key := fmt.Sprintf("%s:%d:%d:%s", m.path, m.Offset, m.End, m.Replacement)
		switch {
		case m.dead:
			mark(m, PruneDeadCode)
		case m.identity:
			mark(m, PruneIdentity)
		case seen[key]:
			mark(m, PruneDuplicate)
		case m.Operator == Relational && !keepROR(m):
			mark(m, PruneSubsumed)
		}
		seen[key] = true
	}
	return counts
}

func keepROR(m *Mutant) bool {
	keep, ok := sufficientROR[m.siteOp]
	if !ok || !m.ordered {
		return true
	}
	for _, k := range keep {
		if k == m.Replacement {
			return true
		}
	}
	return false
}

// PruneCheck validates pruning against a full run (contracts.md MS-6).
type PruneCheck struct {
	Pruned         int `json:"pruned"`
	PrunedSurvived int `json:"prunedSurvived"`
	// EquivalentSurvived counts survivors pruned as equivalent (dead code,
	// identities); surviving is the expected outcome for them.
	EquivalentSurvived int `json:"equivalentSurvived"`
	// Violations counts pruned mutants that survived although every kept
	// mutant of the same expression was killed: gaps pruning would hide.
	Violations int `json:"violations"`
	// WeakSites counts expressions with a survivor in the full run;
	// MissedSites those whose survivors are all pruned.
	WeakSites   int `json:"weakSites"`
	MissedSites int `json:"missedSites"`
}

// CheckPruning applies Prune to a copy of fully evaluated mutants (a
// Config.NoPrune run) and reports what the pruned run would have lost.
func CheckPruning(evaluated []Mutant) PruneCheck {
	ms := append([]Mutant(nil), evaluated...)
	status := make([]Status, len(ms))
	for i := range ms {
		status[i] = ms[i].Status
		ms[i].Status, ms[i].Pruned = StatusPending, ""
	}
	Prune(ms)
	type site struct{ keptAlive, weak, weakKept bool }
	sites := map[string]*site{}
	key := func(m Mutant) string { return fmt.Sprintf("%s#%d", m.path, m.Site) }
	for i, m := range ms {
		s := sites[key(m)]
		if s == nil {
			s = &site{}
			sites[key(m)] = s
		}
		if status[i] == StatusSurvived && !equivalent(m.Pruned) {
			s.weak = true
			if m.Pruned == "" {
				s.keptAlive, s.weakKept = true, true
			}
		}
	}
	var c PruneCheck
	for i, m := range ms {
		if m.Pruned == "" {
			continue
		}
		c.Pruned++
		if status[i] == StatusSurvived {
			c.PrunedSurvived++
			if equivalent(m.Pruned) {
				c.EquivalentSurvived++
			} else if !sites[key(m)].keptAlive {
				c.Violations++
			}
		}
	}
	for _, s := range sites {
		if s.weak {
			c.WeakSites++
			if !s.weakKept {
				c.MissedSites++
			}
		}
	}
	return c
}

func equivalent(reason string) bool { return reason == PruneDeadCode || reason == PruneIdentity }
