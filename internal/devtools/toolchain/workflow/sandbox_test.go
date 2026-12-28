package workflow

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/internal/devtools/toolchain/contract"
)

// TestGateAndCommandDoNotInheritHostSecrets plants sentinel credentials in
// the host environment and proves neither a declared gate nor an
// engine-proposed command can observe them (#160 TM1/TM2, #164).
func TestGateAndCommandDoNotInheritHostSecrets(t *testing.T) {
	envBin, err := exec.LookPath("env")
	if err != nil {
		t.Skip("no env(1) on this platform")
	}
	t.Setenv("KREW_SENTINEL", "sentinel-value-1")
	t.Setenv("CLOUD_API_TOKEN", "sentinel-value-2")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ev := ExecRunner{}.RunGate(context.Background(), root, contract.Gate{ID: "env", Argv: []string{envBin}, Env: []string{"DECLARED=yes"}})
	if ev.Status != model.GatePassed || !strings.Contains(ev.Output, "DECLARED=yes") {
		t.Fatalf("gate: %+v", ev)
	}
	_, out, err := runCommand(context.Background(), root, contract.ToolCall{Tool: contract.ToolRunCommand, Argv: []string{envBin}}, time.Minute, 1<<16, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []string{ev.Output, out} {
		if strings.Contains(o, "sentinel-value") || strings.Contains(o, "KREW_SENTINEL") {
			t.Fatalf("child observed a host sentinel:\n%s", o)
		}
	}
}

func TestGateTimeoutIsReported(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep(1) on this platform")
	}
	root := t.TempDir()
	ev := ExecRunner{Timeout: 200 * time.Millisecond}.RunGate(context.Background(), root, contract.Gate{ID: "slow", Argv: []string{sleep, "30"}})
	if ev.Status != model.GateFailed || ev.ExitCode != -1 || !strings.Contains(ev.Output, "[terminated: timeout]") {
		t.Fatalf("timeout gate: %+v", ev)
	}
	ev = ExecRunner{}.RunGate(context.Background(), root, contract.Gate{ID: "bad", Argv: []string{sleep}, Env: []string{"NOEQUALS"}})
	if ev.Status != model.GateBlocked {
		t.Fatalf("malformed env: %+v", ev)
	}
}

// TestGateSecretReferenceNeverReachesEvidence declares a gate secret by
// reference and checks the resolved value appears in no evidence field (#165).
func TestGateSecretReferenceNeverReachesEvidence(t *testing.T) {
	envBin, err := exec.LookPath("env")
	if err != nil {
		t.Skip("no env(1) on this platform")
	}
	const value = "gate-secret-value-42"
	r := ExecRunner{Lookup: func(k string) (string, bool) { return value, k == "CI_DEPLOY_SECRET" }}
	ev := r.RunGate(context.Background(), t.TempDir(), contract.Gate{ID: "deploy", Argv: []string{envBin},
		Env: []string{"DEPLOY_TOKEN=${env:CI_DEPLOY_SECRET}"}})
	if ev.Status != model.GatePassed {
		t.Fatalf("gate: %+v", ev)
	}
	if got := fmt.Sprintf("%+v", ev); strings.Contains(got, value) {
		t.Fatalf("evidence leaked the secret: %s", got)
	}
	if !strings.Contains(ev.Command, "DEPLOY_TOKEN=${env:CI_DEPLOY_SECRET}") || !strings.Contains(ev.Output, "DEPLOY_TOKEN=[REDACTED]") {
		t.Fatalf("reference not recorded or value not injected+masked: %q / %q", ev.Command, ev.Output)
	}
	ev = ExecRunner{Lookup: func(string) (string, bool) { return "", false }}.RunGate(context.Background(), t.TempDir(),
		contract.Gate{ID: "deploy", Argv: []string{envBin}, Env: []string{"DEPLOY_TOKEN=${env:CI_DEPLOY_SECRET}"}})
	if ev.Status != model.GateBlocked {
		t.Fatalf("missing secret did not block: %+v", ev)
	}
}
