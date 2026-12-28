package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/internal/devtools/conformance/archcheck"
)

func root(t *testing.T) string {
	t.Helper()
	r, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// policyDir holds the analyzer's policy fixtures; the command tests reuse
// them so their verdicts do not depend on the state of the real workspace
// (which still has phase-2 violations, krewire/go#859).
const policyDir = "../../archcheck/testdata/policy"

// fixtureRepo writes the clean base workspace of the policy fixtures (a
// txtar archive) into a temporary directory, plus extra files.
func fixtureRepo(t *testing.T, extra map[string]string) (dir, contract string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(policyDir, "base.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	var cur string
	var b strings.Builder
	for _, line := range strings.SplitAfter(string(data), "\n") {
		trim := strings.TrimRight(line, "\n")
		if strings.HasPrefix(trim, "-- ") && strings.HasSuffix(trim, " --") {
			if cur != "" {
				files[cur] = b.String()
			}
			cur, _ = strings.CutSuffix(strings.TrimPrefix(trim, "-- "), " --")
			b.Reset()
			continue
		}
		b.WriteString(line)
	}
	files[cur] = b.String()
	for k, v := range extra {
		files[k] = v
	}
	dir = t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	contract, err = filepath.Abs(filepath.Join(policyDir, "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, contract
}

// TestExitCodes pins the CI contract: 0 clean, 1 violations, 2 errors.
func TestExitCodes(t *testing.T) {
	clean, contract := fixtureRepo(t, nil)
	var out, errb bytes.Buffer
	if code := run([]string{"-root", clean, "-contract", contract, "-format", "json"}, &out, &errb); code != archcheck.ExitClean {
		t.Fatalf("clean fixture: exit %d\n%s%s", code, out.String(), errb.String())
	}
	var rep archcheck.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.Schema != archcheck.ReportSchema {
		t.Fatalf("json report: %v %q", err, rep.Schema)
	}

	upward, _ := fixtureRepo(t, map[string]string{"lib2/up.go": "package lib2\n\nimport _ \"example.com/core/tool\"\n"})
	out.Reset()
	if code := run([]string{"-root", upward, "-contract", contract}, &out, &errb); code != archcheck.ExitViolation ||
		!strings.Contains(out.String(), "ARCH-L001 [error] upward dependency: example.com/core/lib2") || !strings.Contains(out.String(), "fix:") ||
		!strings.Contains(out.String(), "archcheck: by rule: ARCH-L001=1") {
		t.Fatalf("planted upward import: exit %d\n%s", code, out.String())
	}

	// Withdrawing the approval of the driver the fixture uses makes its
	// import and go.mod requirements violations.
	var c map[string]any
	data, _ := os.ReadFile(contract)
	_ = json.Unmarshal(data, &c)
	c["drivers"].([]any)[0].(map[string]any)["status"] = "proposed"
	mod, _ := json.Marshal(c)
	planted := filepath.Join(t.TempDir(), "contract.json")
	_ = os.WriteFile(planted, mod, 0o644)
	out.Reset()
	if code := run([]string{"-root", clean, "-contract", planted}, &out, &errb); code != archcheck.ExitViolation ||
		!strings.Contains(out.String(), "ARCH-P001 [error] third-party dependency") || !strings.Contains(out.String(), "ARCH-P002 [error] manifest") {
		t.Fatalf("withdrawn driver approval: exit %d\n%s", code, out.String())
	}

	for _, args := range [][]string{{"-root", clean, "-format", "xml"}, {"-root", clean, "-contract", "/nonexistent"}, {"-bogus"}} {
		if code := run(args, &out, &errb); code != archcheck.ExitError {
			t.Errorf("%v: exit %d, want %d", args, code, archcheck.ExitError)
		}
	}
}

func TestSyncDoc(t *testing.T) {
	r := root(t)
	var out, errb bytes.Buffer
	if code := run([]string{"-root", r, "-sync-doc", filepath.Join(r, "docs/foundation/architecture.md")}, &out, &errb); code != archcheck.ExitClean {
		t.Fatalf("architecture.md: exit %d %s", code, out.String())
	}
	stale := filepath.Join(t.TempDir(), "adr.md")
	_ = os.WriteFile(stale, []byte("# ADR\n<!-- archcontract:layers:begin -->\nold table\n<!-- archcontract:layers:end -->\n"), 0o644)
	if code := run([]string{"-root", r, "-sync-doc", stale}, &out, &errb); code != archcheck.ExitViolation {
		t.Fatalf("stale doc: exit %d", code)
	}
	_ = os.WriteFile(stale, []byte("# ADR without markers\n"), 0o644)
	if code := run([]string{"-root", r, "-sync-doc", stale}, &out, &errb); code != archcheck.ExitViolation {
		t.Fatalf("unmarked doc: exit %d", code)
	}
	clean, contract := fixtureRepo(t, nil)
	errb.Reset()
	if code := run([]string{"-root", clean, "-contract", contract, "-latency-budget", "1ns"}, &out, &errb); code != archcheck.ExitClean || !strings.Contains(errb.String(), "over the 1ns budget") {
		t.Fatalf("latency budget: exit %d %q", code, errb.String())
	}
}
