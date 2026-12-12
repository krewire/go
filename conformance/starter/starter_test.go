package starter

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/model"
)

// OutEnv names the directory the report is kept in (CI uploads it).
const OutEnv = "KREWIRE_CONFORMANCE_OUT"

func sources(t *testing.T) map[string]string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a project from a clean clone")
	}
	core, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{"krewire": core}
	for _, name := range []string{"ui", "hub"} {
		out[name] = filepath.Join(filepath.Dir(core), name)
	}
	for name, dir := range out {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			t.Skipf("%s is not a git checkout (a source archive has no history to export): %v", name, err)
		}
	}
	return out
}

func qualify(t *testing.T, o Options) *Report {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	o.Sources, o.Dir = sources(t), t.TempDir()
	rep, err := Run(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// TestStoreStarterFromCleanClone is the conformance fixture of #853.
func TestStoreStarterFromCleanClone(t *testing.T) {
	rep := qualify(t, Options{})
	for name, s := range rep.Sources {
		if s.Dirty {
			t.Logf("%s has uncommitted changes; they are not covered, the report is for %s", name, s.Commit)
		}
	}
	for _, g := range rep.Gates {
		t.Logf("%-8s %-45s %6d ms", g.Status, g.GateID, g.DurationMs)
		if g.Status == model.GateFailed {
			t.Errorf("%s: %s", g.GateID, g.Output)
		}
	}
	if !rep.Verified {
		t.Errorf("not verified: %s", rep.Summary)
	}

	out := os.Getenv(OutEnv)
	if out == "" {
		out = t.TempDir()
	}
	name, err := rep.Write(out)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var got Report
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	// What an agent needs to verify a release candidate from the file alone.
	if got.APIVersion != APIVersion || got.Kind != KindReport || len(got.Sources["krewire"].Commit) < 40 || len(got.Gates) != len(rep.Gates) {
		t.Errorf("report header is incomplete: %+v", got)
	}
	if !t.Failed() && (len(got.Artifacts) != 1 || got.Artifacts[0].Bytes < 1<<20 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(got.Artifacts[0].SHA256)) {
		t.Errorf("artifacts = %+v", got.Artifacts)
	}
}

func wantFailure(t *testing.T, rep *Report, gate, reason string) {
	t.Helper()
	g, ok := rep.Gate("store." + gate)
	if !ok || g.Status != model.GateFailed || !strings.Contains(g.Output, reason) {
		t.Errorf("gate %s = %s %q, want FAILED with %q", gate, g.Status, g.Output, reason)
	}
	if rep.Verified {
		t.Error("the report is verified in spite of a failed gate")
	}
	if last := rep.Gates[len(rep.Gates)-1]; last.Status != model.GateBlocked {
		t.Errorf("%s after the failure = %s, want BLOCKED", last.GateID, last.Status)
	}
}

// TestFixtureFailsWithoutBuildOutput: a build command that exits 0 without
// producing anything is a failure.
func TestFixtureFailsWithoutBuildOutput(t *testing.T) {
	for reason, build := range map[string][]string{
		"output directory is missing": {"go", "version"},
		"output directory is empty":   {"mkdir", "bin"},
	} {
		t.Run(reason, func(t *testing.T) {
			wantFailure(t, qualify(t, Options{Build: build}), "artifacts", reason)
		})
	}
}

// TestFixtureFailsOnUnanchoredIgnorePattern: "shop" is meant for a directory
// at the root and also drops internal/shop.
func TestFixtureFailsOnUnanchoredIgnorePattern(t *testing.T) {
	rep := qualify(t, Options{Mutate: func(project string) error {
		f, err := os.OpenFile(filepath.Join(project, ".gitignore"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = f.WriteString("shop\n")
		return err
	}})
	wantFailure(t, rep, "ignore", `pattern "shop" is not anchored`)
	wantFailure(t, rep, "ignore", `pattern "shop" drops source path internal/shop/`)
}
