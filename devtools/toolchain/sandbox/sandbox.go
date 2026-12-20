// Package sandbox runs constrained child processes for the toolchain: explicit
// argv (no shell), an allowlisted environment, a working directory confined
// to the workspace, a deadline, bounded output, and process-group termination
// on Unix (krewire/krewire#164).
//
// It reduces ambient privilege and bounds lifetime. It is not an OS sandbox:
// the child can still read files the user can read and open network
// connections. See docs/foundation/phase0/process-sandbox.md.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/security/http"
)

// Reason is the structured termination reason of a run.
type Reason string

const (
	ReasonExited     Reason = "exited"      // the process exited on its own (any code)
	ReasonSignaled   Reason = "signaled"    // the process died from a signal it was not sent by us
	ReasonTimeout    Reason = "timeout"     // Spec.Timeout elapsed; the process group was terminated
	ReasonCancelled  Reason = "cancelled"   // the caller's context ended; the process group was terminated
	ReasonStartError Reason = "start_error" // invalid spec, working directory, or exec failure
)

// Defaults.
const (
	DefaultTimeout   = 10 * time.Minute
	DefaultKillGrace = 2 * time.Second
	DefaultMaxOutput = 64 << 10
)

// ToolchainEnvKeys extend sec.DefaultAllowlistEnvKeys with variables the Go
// toolchain and Windows process startup need. Values that look like
// credentials are still dropped by sec.SanitizeChildEnv.
var ToolchainEnvKeys = []string{
	"GOPATH", "GOCACHE", "GOMODCACHE", "GOTOOLCHAIN", "GOFLAGS", "GOPROXY", "GOWORK", "GOROOT",
	"CGO_ENABLED", "GOOS", "GOARCH",
	"SYSTEMROOT", "COMSPEC", "PATHEXT", "USERPROFILE", "LOCALAPPDATA", "APPDATA",
}

// ErrInvalidSpec reports a spec that cannot run.
var ErrInvalidSpec = errors.New("sandbox: invalid spec")

// Spec describes one constrained execution.
type Spec struct {
	// Argv is the program and its arguments; it is never passed to a shell.
	Argv []string
	// Root is the workspace root; Dir is resolved inside it with sec.SafePath.
	Root string
	Dir  string
	// Env holds explicit, non-secret variables (KEY -> value). Keys or values
	// that look like credentials are rejected (sec.SanitizeChildEnv).
	Env map[string]string
	// Inherit lists parent variables to pass through; nil means
	// sec.DefaultAllowlistEnvKeys plus ToolchainEnvKeys.
	Inherit []string
	// ParentEnv replaces os.Environ() as the inheritance source (tests).
	ParentEnv []string
	// Timeout bounds the run (0: DefaultTimeout). KillGrace is the time
	// between SIGTERM and SIGKILL to the process group (0: DefaultKillGrace).
	Timeout, KillGrace time.Duration
	// MaxOutput bounds captured combined output in bytes (0: DefaultMaxOutput).
	MaxOutput int
	// Output, if set, also receives the combined stream as it is produced,
	// after masking.
	Output io.Writer
	// Secrets declares child variables resolved at run time from
	// `${env:NAME}` references (sec.ResolveSecretRefs). Only these reach the
	// child; missing references fail closed with ReasonStartError. Resolved
	// values are masked in every sink and never stored in the Spec or Result.
	Secrets map[string]string
	// Lookup resolves references (nil: os.LookupEnv).
	Lookup func(string) (string, bool)
	// Mask lists additional literal values to mask in output.
	Mask []string
}

// Result is the outcome of Run.
type Result struct {
	Reason    Reason
	ExitCode  int // -1 unless Reason is ReasonExited
	Output    string
	Truncated bool
	Bytes     int64 // total bytes produced, including those not captured
	Duration  time.Duration
	Err       error // set for ReasonStartError
}

// Env builds the child environment for spec without running anything.
func Env(spec Spec) ([]string, error) {
	inherit := spec.Inherit
	if inherit == nil {
		inherit = append(append([]string(nil), sec.DefaultAllowlistEnvKeys...), ToolchainEnvKeys...)
	}
	if len(inherit) == 0 {
		inherit = []string{"PATH"}
	}
	return sec.SanitizeChildEnv(sec.EnvConfig{ParentEnv: spec.ParentEnv, Allowlist: inherit, Overrides: spec.Env})
}

// WorkDir validates spec.Dir against spec.Root and returns the host path.
func WorkDir(spec Spec) (string, error) {
	if strings.TrimSpace(spec.Root) == "" {
		return "", fmt.Errorf("%w: workspace root is required", ErrInvalidSpec)
	}
	dir := spec.Dir
	if dir == "" {
		dir = "."
	}
	p, err := sec.SafePath(spec.Root, dir, sec.WithRejectAbsolute())
	if err != nil {
		return "", fmt.Errorf("%w: working directory: %w", ErrInvalidSpec, err)
	}
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%w: working directory %q is not a directory in the workspace", ErrInvalidSpec, dir)
	}
	return p, nil
}

// Run executes spec. It always returns a Result; Err is set only for
// ReasonStartError.
func Run(ctx context.Context, spec Spec) Result {
	start := time.Now()
	fail := func(err error) Result {
		return Result{Reason: ReasonStartError, ExitCode: -1, Err: err, Duration: time.Since(start)}
	}
	if len(spec.Argv) == 0 || spec.Argv[0] == "" {
		return fail(fmt.Errorf("%w: argv is empty", ErrInvalidSpec))
	}
	dir, err := WorkDir(spec)
	if err != nil {
		return fail(err)
	}
	env, err := Env(spec)
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrInvalidSpec, err))
	}
	secrets, err := sec.ResolveSecretRefs(spec.Secrets, spec.Lookup)
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrInvalidSpec, err))
	}
	env = append(env, secrets.Env()...)
	timeout, grace, max := spec.Timeout, spec.KillGrace, spec.MaxOutput
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if grace <= 0 {
		grace = DefaultKillGrace
	}
	if max <= 0 {
		max = DefaultMaxOutput
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	capture := &boundedBuffer{max: max}
	var sink io.Writer = capture
	if spec.Output != nil {
		sink = &teeWriter{a: capture, b: spec.Output}
	}
	// Masking sits in front of every sink: raw secret bytes never reach the
	// capture buffer or the streamed Output (#165).
	masker := sec.NewMaskingWriter(sink, append(secrets.Values(), spec.Mask...)...)
	out := io.Writer(masker)
	cmd := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, out, out
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return fail(err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var waitErr error
	stoppedBy := Reason("")
	select {
	case waitErr = <-done:
	case <-runCtx.Done():
		stoppedBy = ReasonCancelled
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			stoppedBy = ReasonTimeout
		}
		terminateGroup(cmd)
		select {
		case waitErr = <-done:
		case <-time.After(grace):
			killGroup(cmd)
			waitErr = <-done
		}
	}
	// Descendants must not outlive the run, even when the leader exited
	// cleanly and left a background process behind.
	killGroup(cmd)
	_ = masker.Close()

	res := Result{Output: capture.String(), Truncated: capture.truncated(), Bytes: capture.total(), Duration: time.Since(start), ExitCode: -1}
	var exit *exec.ExitError
	switch {
	case stoppedBy != "":
		res.Reason = stoppedBy
	case waitErr == nil:
		res.Reason, res.ExitCode = ReasonExited, 0
	case errors.As(waitErr, &exit) && exit.ExitCode() >= 0:
		res.Reason, res.ExitCode = ReasonExited, exit.ExitCode()
	case errors.As(waitErr, &exit):
		res.Reason = ReasonSignaled
	default:
		res.Reason, res.Err = ReasonStartError, waitErr
	}
	return res
}

// boundedBuffer keeps the first max bytes and counts the rest.
type boundedBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
	n   int64
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n += int64(len(p))
	if room := b.max - len(b.buf); room > 0 {
		b.buf = append(b.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func (b *boundedBuffer) truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.n > int64(len(b.buf))
}
func (b *boundedBuffer) total() int64 { b.mu.Lock(); defer b.mu.Unlock(); return b.n }

type teeWriter struct{ a, b io.Writer }

func (t *teeWriter) Write(p []byte) (int, error) {
	_, _ = t.a.Write(p)
	_, err := t.b.Write(p)
	return len(p), err
}
