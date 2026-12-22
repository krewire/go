// Package phase0 is the Phase 0 conformance gate (krewire/krewire#167). It
// runs one fixed set of required gates — architecture contract, AST boundary
// enforcement, manifest validation, SafeRoot, process execution, and secret
// hygiene — and emits a source-bound, redacted report. A certification is
// issued only when every required gate passed on a clean, identified commit.
//
// It owns no validation logic: architecture gates call conformance/archcheck
// in process, and the other gates run each component's own adversarial tests
// through toolchain/workflow.ExecRunner (sandboxed, bounded, redacted). The
// same entry point serves local runs and CI and needs no LLM credentials.
package phase0

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/devtools/conformance/archcheck"
	"pkg.krewire.com/go/devtools/toolchain/contract"
	"pkg.krewire.com/go/devtools/toolchain/sandbox"
	"pkg.krewire.com/go/devtools/toolchain/workflow"
)

// Schema identifies the report format.
const Schema = "krewire.phase0.report/v1"

// ContractVersion is the architecture contract version this gate set was
// qualified against. A different contract version fails the gate (stale
// version) until the gate set is re-qualified and this constant updated.
const ContractVersion = "1.2.0"

// Stable gate IDs.
const (
	GateArchContract = "P0-ARCH-CONTRACT"
	GateAST          = "P0-AST"
	GateManifest     = "P0-MANIFEST"
	GateSafeRoot     = "P0-SAFEROOT"
	GateProcess      = "P0-PROCESS"
	GateSecrets      = "P0-SECRETS"
)

// TestGate is a required gate backed by named component tests. Every listed
// test must report PASS; a test that is missing, skipped, or failing fails
// the gate, so a renamed or skipped test cannot pass silently.
type TestGate struct {
	ID    string
	Issue string
	Pkg   string   // workspace-relative package pattern, e.g. ./security/http
	Tests []string // exact top-level test names
}

// TestGates is the fixed list of component-backed gates.
var TestGates = []TestGate{
	{GateManifest, "#162", "./runtime/workgraph", []string{"TestManifestErrors"}},
	{GateSafeRoot, "#163", "./security/http", []string{"TestSafeWorkspace_RejectsHostileNames", "TestSafeWorkspace_SymlinkEscapes",
		"TestSafeWorkspace_AtomicWrite", "TestSafeWorkspace_ErrorsAreTypedAndRelative", "TestSafeWorkspace_RelativeSymlinkSwapRace"}},
	{GateSafeRoot, "#163", "./devtools/toolchain/workflow", []string{"TestApplyFileIsConfined"}},
	{GateProcess, "#164", "./devtools/toolchain/sandbox", []string{"TestInheritedSentinelIsNotPassed", "TestTimeoutAndCancellation",
		"TestExitCodeAndOutputBound", "TestWorkingDirectoryIsConfined", "TestArgvIsNotShellInterpreted", "TestRepeatedStartStop"}},
	{GateProcess, "#164", "./devtools/toolchain/workflow", []string{"TestGateAndCommandDoNotInheritHostSecrets", "TestGateTimeoutIsReported"}},
	{GateSecrets, "#165", "./security/http", []string{"TestMaskingWriter_EveryBoundary", "TestMaskingWriter_OverlappingAndRepeated",
		"TestMaskingWriter_LongRandomStream", "TestMaskingWriter_CloseMasksPartialSecret", "TestResolveSecretRefs"}},
	{GateSecrets, "#165", "./devtools/toolchain/sandbox", []string{"TestDeclaredSecretIsInjectedAndMaskedInEverySink"}},
	{GateSecrets, "#165", "./devtools/toolchain/workflow", []string{"TestGateSecretReferenceNeverReachesEvidence"}},
}

// UnixOnlyTests are required on Unix and reported as unsupported elsewhere.
var UnixOnlyTests = TestGate{GateProcess, "#164", "./devtools/toolchain/sandbox", []string{"TestGrandchildTerminated"}}

// Options configures Run.
type Options struct {
	Root     string                // core repository root (directory with go.work)
	Contract string                // contract path; default <Root>/conformance/architecture.json
	Runner   workflow.GateRunner   // default workflow.ExecRunner
	Commit   string                // source commit; default `git rev-parse HEAD`
	Dirty    *bool                 // working-tree state; default from `git status --porcelain`
	GOOS     string                // platform; default runtime GOOS
	Eval     archcheck.EvalOptions // passed to the analyzer
}

// Report is the gate result.
type Report struct {
	Schema          string                       `json:"schema"`
	Commit          string                       `json:"commit"`
	Dirty           bool                         `json:"dirty"`
	ContractVersion string                       `json:"contractVersion"`
	GateSetVersion  string                       `json:"gateSetVersion"`
	Platform        string                       `json:"platform"`
	Gates           []model.VerificationEvidence `json:"gates"`
	Passed          bool                         `json:"passed"`
	Summary         string                       `json:"summary"`
	Certified       bool                         `json:"certified"`
	Certificate     string                       `json:"certificate,omitempty"` // sha256 over commit + gate evidence hashes
	NotCertified    string                       `json:"notCertifiedReason,omitempty"`
}

// ExitCode is 0 when every required gate passed, 1 otherwise.
func (r *Report) ExitCode() int {
	if r.Passed {
		return 0
	}
	return 1
}

// Run executes every required gate and returns the report.
func Run(ctx context.Context, opts Options) *Report {
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.Contract == "" {
		opts.Contract = filepath.Join(opts.Root, archcheck.DefaultContractPath)
	}
	if opts.Runner == nil {
		opts.Runner = workflow.ExecRunner{Timeout: 10 * time.Minute, MaxOutput: 64 << 10}
	}
	if opts.Commit == "" {
		opts.Commit = gitOut(ctx, opts.Root, "rev-parse", "HEAD")
	}
	if opts.Dirty == nil {
		d := gitOut(ctx, opts.Root, "status", "--porcelain") != ""
		opts.Dirty = &d
	}
	rep := &Report{Schema: Schema, Commit: opts.Commit, Dirty: *opts.Dirty, GateSetVersion: ContractVersion, Platform: opts.GOOS}

	rep.Gates = append(rep.Gates, archGates(opts, rep)...)
	byID := map[string]*model.VerificationEvidence{}
	order := []string{}
	gates := append([]TestGate(nil), TestGates...)
	if opts.GOOS != "windows" && opts.GOOS != "plan9" && opts.GOOS != "js" && opts.GOOS != "wasip1" {
		gates = append(gates, UnixOnlyTests)
	}
	for _, tg := range gates {
		ev := runTestGate(ctx, opts, tg)
		if prev, ok := byID[tg.ID]; ok {
			merge(prev, ev)
			continue
		}
		byID[tg.ID] = &ev
		order = append(order, tg.ID)
	}
	for _, id := range order {
		ev := byID[id]
		ev.EvidenceHash = ev.ComputeHash(opts.Commit)
		rep.Gates = append(rep.Gates, *ev)
	}
	rep.Passed, rep.Summary = model.EvaluateTaskVerification(rep.Gates)
	certify(rep)
	return rep
}

func certify(rep *Report) {
	switch {
	case !rep.Passed:
		rep.NotCertified = "a required gate did not pass"
	case !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(rep.Commit):
		rep.NotCertified = "source commit unknown"
	case rep.Dirty:
		rep.NotCertified = "working tree has uncommitted changes; evidence is not bound to the commit"
	default:
		h := sha256.New()
		fmt.Fprintf(h, "%s|%s|%s|%s", Schema, rep.Commit, rep.ContractVersion, rep.Platform)
		for _, g := range rep.Gates {
			fmt.Fprintf(h, "|%s=%s", g.GateID, g.EvidenceHash)
		}
		rep.Certified, rep.Certificate = true, hex.EncodeToString(h.Sum(nil))
	}
}

// archGates runs the contract and analyzer gates in process.
func archGates(opts Options, rep *Report) []model.VerificationEvidence {
	contractEv := model.VerificationEvidence{GateID: GateArchContract, Type: model.GateTypeLayering, Required: true,
		Description: "architecture contract valid, current, and matching go.work (#161)", Command: "archcheck.LoadContract + CheckInventory"}
	astEv := model.VerificationEvidence{GateID: GateAST, Type: model.GateTypeLayering, Required: true,
		Description: "AST boundary enforcement over all core modules (#166)", Command: "archcheck.Scan (full)"}
	start := time.Now()
	c, err := archcheck.LoadContract(opts.Contract)
	if err != nil {
		contractEv.Status, contractEv.ExitCode, contractEv.Output = model.GateFailed, archcheck.ExitError, err.Error()
		astEv.Status, astEv.ExitCode, astEv.Output = model.GateBlocked, -1, "contract unavailable"
		return seal(opts.Commit, contractEv, astEv)
	}
	rep.ContractVersion = c.Version
	var out bytes.Buffer
	inv, err := c.CheckInventory(opts.Root)
	switch {
	case err != nil:
		contractEv.Status, contractEv.ExitCode, contractEv.Output = model.GateFailed, archcheck.ExitError, err.Error()
	case c.Version != ContractVersion:
		contractEv.Status, contractEv.ExitCode = model.GateFailed, 1
		contractEv.Output = fmt.Sprintf("stale version: contract %s, gate set qualified for %s; re-qualify the gate set", c.Version, ContractVersion)
	case len(inv) > 0:
		contractEv.Status, contractEv.ExitCode = model.GateFailed, 1
		(&archcheck.Report{Findings: inv, Blocking: len(inv)}).WriteText(&out)
		contractEv.Output = out.String()
	default:
		contractEv.Status, contractEv.Output = model.GatePassed, "contract "+c.Version+" valid; inventory matches go.work"
	}
	contractEv.DurationMs = time.Since(start).Milliseconds()

	start = time.Now()
	r, err := c.Scan(opts.Root, archcheck.Options{Eval: opts.Eval})
	out.Reset()
	if err != nil {
		astEv.Status, astEv.ExitCode, astEv.Output = model.GateBlocked, archcheck.ExitError, err.Error()
	} else {
		_ = r.WriteText(&out)
		astEv.ExitCode, astEv.Output = r.ExitCode(), tail(out.String(), 64<<10)
		astEv.Status = model.GatePassed
		if r.ExitCode() != archcheck.ExitClean {
			astEv.Status = model.GateFailed
		}
	}
	astEv.DurationMs = time.Since(start).Milliseconds()
	return seal(opts.Commit, contractEv, astEv)
}

func seal(commit string, evs ...model.VerificationEvidence) []model.VerificationEvidence {
	for i := range evs {
		evs[i].EvidenceHash = evs[i].ComputeHash(commit)
	}
	return evs
}

var passRe = regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL|SKIP): (\S+)`)

// runTestGate runs the named tests with -v and checks each one's verdict.
func runTestGate(ctx context.Context, opts Options, tg TestGate) model.VerificationEvidence {
	argv := []string{"go", "test", "-count=1", "-v", "-run", "^(" + strings.Join(tg.Tests, "|") + ")$", tg.Pkg}
	g := contract.Gate{ID: tg.ID, Type: model.GateTypeSecurity, Argv: argv, Required: true, Env: []string{"CGO_ENABLED=0"}}
	ev := opts.Runner.RunGate(ctx, opts.Root, g)
	ev.Description = "component adversarial tests (" + tg.Issue + ")"
	verdict := map[string]string{}
	for _, m := range passRe.FindAllStringSubmatch(ev.Output, -1) {
		verdict[m[2]] = m[1]
	}
	var problems []string
	for _, name := range tg.Tests {
		switch verdict[name] {
		case "PASS":
		case "":
			problems = append(problems, name+": missing (not run or renamed)")
		default:
			problems = append(problems, name+": "+verdict[name])
		}
	}
	if len(problems) > 0 && ev.Status == model.GatePassed {
		ev.Status, ev.ExitCode = model.GateFailed, 1
	}
	if len(problems) > 0 {
		ev.Output = "phase0: " + strings.Join(problems, "; ") + "\n" + ev.Output
	}
	ev.Output = tail(ev.Output, 16<<10)
	return ev
}

// merge folds another run of the same gate ID into ev: any failure wins.
func merge(ev *model.VerificationEvidence, next model.VerificationEvidence) {
	ev.Command += " && " + next.Command
	ev.DurationMs += next.DurationMs
	ev.Output = tail(ev.Output+"\n"+next.Output, 32<<10)
	rank := map[model.VerificationStatus]int{model.GatePassed: 0, model.GateSkipped: 1, model.GateFailed: 2, model.GateBlocked: 3}
	if rank[next.Status] > rank[ev.Status] {
		ev.Status, ev.ExitCode = next.Status, next.ExitCode
	}
}

func tail(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return "[truncated]\n" + s[len(s)-max:]
}

func gitOut(ctx context.Context, root string, args ...string) string {
	res := sandbox.Run(ctx, sandbox.Spec{Argv: append([]string{"git"}, args...), Root: root, Timeout: 30 * time.Second})
	if res.Reason != sandbox.ReasonExited || res.ExitCode != 0 {
		return ""
	}
	return strings.TrimSpace(res.Output)
}
