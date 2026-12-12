package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":  "module example.com/gate\n\ngo 1.22\n",
		"gate.go": "package gate\n\nfunc Max(a, b int) int {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n",
		"gate_test.go": "package gate\n\nimport \"testing\"\n\nfunc TestMax(t *testing.T) {\n\tif Max(1, 2) != 2 || Max(3, 1) != 3 {\n\t\tt.Fatal(\"max\")\n\t}\n}\n\n" +
			"func TestBroken(t *testing.T) {\n\tif Max(0, 0) != 1 {\n\t\tt.Fatal(\"known failure\")\n\t}\n}\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GITHUB_ACTIONS", "")
	return dir
}

func TestUsageErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{nil, {"bogus"}, {"mutate"}, {"quarantine"}, {"test", "-nope"}} {
		if code := run(context.Background(), args, &out, &errOut); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestLanesAndMutationGate(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns go test")
	}
	dir := module(t)
	ctx := context.Background()
	var out, errOut bytes.Buffer
	if code := run(ctx, []string{"test", "-C", dir, "-quarantine", filepath.Join(dir, "none.json")}, &out, &errOut); code != 1 {
		t.Fatalf("failing test must gate: exit %d\n%s%s", code, out.String(), errOut.String())
	}
	q := filepath.Join(dir, ".krew", "quarantine.json")
	os.MkdirAll(filepath.Dir(q), 0o755)
	os.WriteFile(q, []byte(`{"version":1,"entries":[{"package":"example.com/gate","test":"TestBroken","category":"unclassified","reason":"fixture","since":"2027-01-04","pass":0,"fail":1}]}`), 0o644)
	out.Reset()
	report := filepath.Join(dir, "report.json")
	code := run(ctx, []string{"test", "-C", dir, "-quarantine", q, "-virtual-time", "-perturb", "1", "-json", report}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "quarantine lane (non-blocking): 0 passed, 1 failed") {
		t.Fatalf("quarantined failure must not gate: exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if b, err := os.ReadFile(report); err != nil || !json.Valid(b) {
		t.Fatalf("report: %v", err)
	}

	// Mutation: drop the failing test so the baseline passes.
	os.WriteFile(filepath.Join(dir, "gate_test.go"), []byte("package gate\n\nimport \"testing\"\n\nfunc TestMax(t *testing.T) {\n\tif Max(1, 2) != 2 || Max(3, 1) != 3 {\n\t\tt.Fatal(\"max\")\n\t}\n}\n"), 0o644)
	out.Reset()
	mrep := filepath.Join(dir, "mutation.json")
	if code := run(ctx, []string{"mutate", "-min", "0.5", "-json", mrep, dir}, &out, &errOut); code != 0 {
		t.Fatalf("mutate -min 0.5: exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "survived") {
		t.Fatalf("a >= b is equivalent here and must survive:\n%s", out.String())
	}
	if code := run(ctx, []string{"mutate", "-min", "0.99", "-baseline", mrep, dir}, &out, &errOut); code != 1 {
		t.Fatalf("mutate -min 0.99 must fail the gate: exit %d", code)
	}
}
