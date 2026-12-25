package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/internal/devtools/toolchain/contract"
	"pkg.krewire.com/go/internal/devtools/toolchain/policy"
	"pkg.krewire.com/go/internal/devtools/toolchain/sandbox"
	"pkg.krewire.com/go/security/http"
)

// GateRunner executes one deterministic quality gate. It never needs an LLM.
type GateRunner interface {
	RunGate(ctx context.Context, root string, g contract.Gate) model.VerificationEvidence
}

// ExecRunner runs gates as argv processes (no shell) in the repository
// through sandbox.Run: allowlisted environment, confined working directory,
// deadline, bounded output, process-group termination (#164).
type ExecRunner struct {
	// Timeout bounds each gate; 0 means ten minutes.
	Timeout time.Duration
	// MaxOutput truncates recorded output; 0 means 64 KiB.
	MaxOutput int
	// Secrets are literal values scrubbed from output in addition to the
	// credential patterns pkg/sec recognizes.
	Secrets []string
	// Commit is the source revision the evidence hash binds to.
	Commit string
	// Inherit lists host variables gates may see; nil means
	// sandbox defaults (sec.DefaultAllowlistEnvKeys + sandbox.ToolchainEnvKeys).
	Inherit []string
	// Lookup resolves `${env:NAME}` references in gate env (nil: os.LookupEnv).
	Lookup func(string) (string, bool)
}

// gateEnv splits KEY=VALUE declarations into explicit values and secret
// references (`KEY=${env:NAME}`). References are resolved by sandbox.Run at
// execution time; the declaration, never the value, is what evidence records.
func gateEnv(decl []string) (env, secrets map[string]string, err error) {
	env, secrets = map[string]string{}, map[string]string{}
	for _, kv := range decl {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return nil, nil, fmt.Errorf("gate env %q is not KEY=VALUE", kv)
		}
		if strings.HasPrefix(v, "${") {
			secrets[k] = v
		} else {
			env[k] = v
		}
	}
	return env, secrets, nil
}

// RunGate implements GateRunner.
func (r ExecRunner) RunGate(ctx context.Context, root string, g contract.Gate) model.VerificationEvidence {
	timeout, max := r.Timeout, r.MaxOutput
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	if max <= 0 {
		max = 64 << 10
	}
	ev := model.VerificationEvidence{GateID: g.ID, Type: g.Type, Command: strings.Join(append(append([]string(nil), g.Env...), g.Argv...), " "),
		Description: "deterministic gate " + g.ID, Required: g.Required}
	env, secrets, err := gateEnv(g.Env)
	res := sandbox.Result{Reason: sandbox.ReasonStartError, ExitCode: -1, Err: err}
	if err == nil {
		res = sandbox.Run(ctx, sandbox.Spec{Argv: g.Argv, Root: root, Env: env, Secrets: secrets, Lookup: r.Lookup,
			Mask: r.Secrets, Inherit: r.Inherit, Timeout: timeout, MaxOutput: max})
	}
	ev.DurationMs = res.Duration.Milliseconds()
	ev.Output = policy.Redact(res.Output, max, r.Secrets...)
	switch {
	case res.Reason == sandbox.ReasonExited && res.ExitCode == 0:
		ev.Status = model.GatePassed
		if g.FailOnOutput && strings.TrimSpace(res.Output) != "" {
			ev.Status, ev.ExitCode = model.GateFailed, 1
		}
	case res.Reason == sandbox.ReasonExited:
		ev.Status, ev.ExitCode = model.GateFailed, res.ExitCode
	case res.Reason == sandbox.ReasonStartError:
		ev.Status, ev.ExitCode = model.GateBlocked, -1
		ev.Output = policy.Redact(res.Err.Error(), max, r.Secrets...)
	default:
		ev.Status, ev.ExitCode = model.GateFailed, -1
		ev.Output += "\n[terminated: " + string(res.Reason) + "]"
	}
	ev.EvidenceHash = ev.ComputeHash(r.Commit)
	return ev
}

// Verify runs the task's required gates and evaluates them with
// model.EvaluateTaskVerification. It is the whole of `krew verify` and is
// what the agentic flow calls: verification is never delegated to an engine.
func Verify(ctx context.Context, root string, pctx *contract.ProjectContext, gateIDs []string, run GateRunner, ledger *model.VerificationLedger, commit string) contract.VerificationSection {
	vs := contract.VerificationSection{Gates: []model.VerificationEvidence{}, GitCommit: commit}
	for _, id := range gateIDs {
		g, ok := pctx.Gate(id)
		if !ok {
			vs.Gates = append(vs.Gates, model.VerificationEvidence{GateID: id, Required: true, Status: model.GateBlocked,
				Type: model.GateTypeCustom, Output: "gate is not declared in the project context"})
			continue
		}
		if ctx.Err() != nil {
			vs.Gates = append(vs.Gates, model.VerificationEvidence{GateID: id, Type: g.Type, Required: g.Required,
				Command: strings.Join(g.Argv, " "), Status: model.GateBlocked, Output: ctx.Err().Error()})
			continue
		}
		vs.Gates = append(vs.Gates, run.RunGate(ctx, root, g))
	}
	vs.Verified, vs.Summary = model.EvaluateTaskVerification(vs.Gates)
	if ledger != nil {
		if b, err := ledger.AppendBlock(commit, vs.Gates); err == nil {
			vs.LedgerBlockHash = b.BlockHash
		}
	}
	return vs
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}

// applyFile performs an authorized write_file or delete_file through a
// descriptor-rooted workspace (sec.SafeWorkspace, os.Root): the authorizer's
// sec.SafePath check is advisory, and every read, write, and delete here is
// confined again at the moment it happens, so a symlink swapped in after
// authorization cannot redirect it (#163). Writes are atomic.
func applyFile(root string, call contract.ToolCall) (*model.FileMutation, error) {
	ws, err := sec.OpenSafeWorkspace(root)
	if err != nil {
		return nil, err
	}
	defer ws.Close()
	old, readErr := ws.ReadFile(call.Path)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return nil, readErr
	}
	m := &model.FileMutation{Path: call.Path, LinesRemoved: countLines(string(old))}
	if call.Tool == contract.ToolDeleteFile {
		m.Action = "deleted"
		return m, ws.Remove(call.Path)
	}
	m.Action, m.LinesAdded = "modified", countLines(call.Content)
	if readErr != nil {
		m.Action = "created"
	}
	sum := sha256.Sum256([]byte(call.Content))
	m.ContentHash = hex.EncodeToString(sum[:])
	return m, ws.WriteFileAtomic(call.Path, []byte(call.Content), 0o644)
}
