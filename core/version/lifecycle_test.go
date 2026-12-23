package version

import (
	"testing"
	"time"
)

func TestEvaluateLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

	active := EvaluateLifecycle(MustParseVersion("0.4.3"), now)
	if active.Status != StatusActive || active.Deprecated || active.EOL {
		t.Fatalf("0.4.3 = %+v, want active", active)
	}

	dep := EvaluateLifecycle(MustParseVersion("0.2.5"), now)
	if dep.Status != StatusDeprecated || !dep.Deprecated || dep.EOL {
		t.Fatalf("0.2.5 = %+v, want deprecated", dep)
	}
	if dep.DaysUntilEOL <= 0 {
		t.Fatalf("0.2.5 DaysUntilEOL = %d, want > 0", dep.DaysUntilEOL)
	}

	eol := EvaluateLifecycle(MustParseVersion("0.1.9"), now)
	if eol.Status != StatusEOL || !eol.EOL || !eol.Deprecated {
		t.Fatalf("0.1.9 = %+v, want eol", eol)
	}
}

func TestCompatibleRangeAndNextBreaking(t *testing.T) {
	v0 := MustParseVersion("0.4.3")
	if got := v0.CompatibleRange(); got != ">=0.4.3 <0.5.0" {
		t.Errorf("0.4.3 range = %q, want >=0.4.3 <0.5.0", got)
	}
	if got := v0.NextBreakingVersion().String(); got != "0.5.0" {
		t.Errorf("0.4.3 next breaking = %q, want 0.5.0", got)
	}

	v1 := MustParseVersion("1.2.0")
	if got := v1.CompatibleRange(); got != ">=1.2.0 <2.0.0" {
		t.Errorf("1.2.0 range = %q, want >=1.2.0 <2.0.0", got)
	}
	if got := v1.NextBreakingVersion().String(); got != "2.0.0" {
		t.Errorf("1.2.0 next breaking = %q, want 2.0.0", got)
	}
}

func TestCheckGoToolchain(t *testing.T) {
	if err := CheckGoToolchain("go1.23.4", "1.22.0"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := CheckGoToolchain("go1.20.1", "1.22.0"); err == nil {
		t.Fatal("expected error for go1.20.1 < 1.22.0")
	}
}

func TestCheckCompatibilityReport(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	actual := map[string]Version{
		"krewire": MustParseVersion("0.4.3"),
		"legacy":  MustParseVersion("0.1.0"),
		"old":     MustParseVersion("0.2.1"),
	}
	reqs := map[string]map[string]Version{
		"app": {
			"krewire": MustParseVersion("0.4.0"),
		},
	}

	issues := CheckCompatibilityReport(actual, reqs, now)
	var sawEOL, sawDep bool
	for _, is := range issues {
		if is.Kind == "eol" && is.Consumer == "legacy" {
			sawEOL = true
		}
		if is.Kind == "deprecated" && is.Consumer == "old" {
			sawDep = true
		}
	}
	if !sawEOL || !sawDep {
		t.Fatalf("expected both eol and deprecated issues, got %+v", issues)
	}
}

func TestAllDeprecations(t *testing.T) {
	deps := AllDeprecations()
	if len(deps) == 0 {
		t.Fatal("expected at least one deprecation notice")
	}
}
