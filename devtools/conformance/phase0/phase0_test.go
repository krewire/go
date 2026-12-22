package phase0

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/devtools/conformance/archcheck"
	"pkg.krewire.com/go/devtools/toolchain/contract"
)

// fakeRunner answers `go test -v -run ^(A|B)$ pkg` with a verdict per test,
// so orchestration failures can be injected without running components.
type fakeRunner struct {
	verdict map[string]string // test name -> PASS/FAIL/SKIP/"" (omitted)
	blocked bool
}

func (f fakeRunner) RunGate(_ context.Context, _ string, g contract.Gate) model.VerificationEvidence {
	ev := model.VerificationEvidence{GateID: g.ID, Required: g.Required, Command: strings.Join(g.Argv, " "), Status: model.GatePassed}
	if f.blocked {
		ev.Status, ev.ExitCode = model.GateBlocked, -1
		return ev
	}
	run := g.Argv[5]
	var out strings.Builder
	for _, name := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(run, "^("), ")$"), "|") {
		v, ok := f.verdict[name]
		if !ok {
			v = "PASS"
		}
		if v == "" {
			continue
		}
		out.WriteString("--- " + v + ": " + name + " (0.00s)\n")
		if v == "FAIL" {
			ev.Status, ev.ExitCode = model.GateFailed, 1
		}
	}
	ev.Output = out.String()
	return ev
}

const sha = "0123456789abcdef0123456789abcdef01234567"

func root(t *testing.T) string {
	t.Helper()
	r, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func run(t *testing.T, opts Options) *Report {
	t.Helper()
	if opts.Root == "" {
		opts.Root = root(t)
	}
	if opts.Commit == "" {
		opts.Commit = sha
	}
	if opts.Dirty == nil {
		clean := false
		opts.Dirty = &clean
	}
	if opts.GOOS == "" {
		opts.GOOS = "linux"
	}
	return Run(context.Background(), opts)
}

func status(rep *Report, id string) model.VerificationStatus {
	for _, g := range rep.Gates {
		if g.GateID == id {
			return g.Status
		}
	}
	return ""
}

func TestAllGatesPassCertifies(t *testing.T) {
	rep := run(t, Options{Runner: fakeRunner{}})
	if !rep.Passed || !rep.Certified || len(rep.Certificate) != 64 || rep.ExitCode() != 0 || len(rep.Gates) != 6 {
		t.Fatalf("report: %+v", rep)
	}
	for _, id := range []string{GateArchContract, GateAST, GateManifest, GateSafeRoot, GateProcess, GateSecrets} {
		if status(rep, id) != model.GatePassed {
			t.Errorf("%s: %s", id, status(rep, id))
		}
	}
}

// TestInjectedFailuresFailClosed: each injected condition yields a non-zero
// result and no certificate.
func TestInjectedFailuresFailClosed(t *testing.T) {
	plant := func(mut func(map[string]any)) string {
		data, _ := os.ReadFile(filepath.Join(root(t), archcheck.DefaultContractPath))
		var c map[string]any
		_ = json.Unmarshal(data, &c)
		mut(c)
		out, _ := json.Marshal(c)
		p := filepath.Join(t.TempDir(), "contract.json")
		_ = os.WriteFile(p, out, 0o644)
		return p
	}
	cases := []struct {
		name string
		opts Options
		gate string
	}{
		{"redaction bypass (component test fails)", Options{Runner: fakeRunner{verdict: map[string]string{"TestMaskingWriter_EveryBoundary": "FAIL"}}}, GateSecrets},
		{"symlink escape test missing", Options{Runner: fakeRunner{verdict: map[string]string{"TestSafeWorkspace_SymlinkEscapes": ""}}}, GateSafeRoot},
		{"inherited secret test skipped", Options{Runner: fakeRunner{verdict: map[string]string{"TestInheritedSentinelIsNotPassed": "SKIP"}}}, GateProcess},
		{"process-tree leak (unsupported-required on unix)", Options{Runner: fakeRunner{verdict: map[string]string{"TestGrandchildTerminated": "SKIP"}}}, GateProcess},
		{"malformed manifest accepted", Options{Runner: fakeRunner{verdict: map[string]string{"TestManifestErrors": "FAIL"}}}, GateManifest},
		{"runner unavailable", Options{Runner: fakeRunner{blocked: true}}, GateManifest},
		{"forbidden dependency", Options{Runner: fakeRunner{}, Contract: plant(func(c map[string]any) {
			c["forbiddenEdges"] = append(c["forbiddenEdges"].([]any), map[string]any{"from": "pkg.krewire.com/go/web", "to": "pkg.krewire.com/go/core", "rationale": "planted"})
		})}, GateAST},
		{"stale contract version", Options{Runner: fakeRunner{}, Contract: plant(func(c map[string]any) { c["version"] = "9.0.0" })}, GateArchContract},
		{"malformed contract", Options{Runner: fakeRunner{}, Contract: plant(func(c map[string]any) { c["bogus"] = 1 })}, GateArchContract},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := run(t, tc.opts)
			if rep.Passed || rep.Certified || rep.ExitCode() == 0 || status(rep, tc.gate) == model.GatePassed {
				t.Fatalf("not caught: gate %s=%s passed=%v certified=%v", tc.gate, status(rep, tc.gate), rep.Passed, rep.Certified)
			}
		})
	}
}

func TestCertificationNeedsCleanIdentifiedCommit(t *testing.T) {
	dirty := true
	if rep := run(t, Options{Runner: fakeRunner{}, Dirty: &dirty}); !rep.Passed || rep.Certified {
		t.Fatalf("dirty tree certified: %+v", rep.NotCertified)
	}
	if rep := run(t, Options{Runner: fakeRunner{}, Commit: "unknown"}); rep.Certified {
		t.Fatal("unknown commit certified")
	}
	if rep := run(t, Options{Runner: fakeRunner{}, GOOS: "windows"}); !rep.Passed {
		t.Fatalf("windows gate set: %s", rep.Summary)
	}
}
