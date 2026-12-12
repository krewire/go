// Package gotest runs `go test` child processes and parses their test2json
// event stream. It is the execution port shared by the quarantine runner and
// the mutation engine (krewire/krewire#179): both take an Executor, so a
// driver such as krew can substitute a stricter supervisor (for example
// toolchain/sandbox) without either package depending on it.
package gotest

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Command is one child-process request. Args[0] is the program; it is never
// run through a shell.
type Command struct {
	Dir     string
	Args    []string
	Env     []string // extra KEY=VALUE pairs appended to the inherited allowlist
	Timeout time.Duration
}

// Result is the outcome of a Command.
type Result struct {
	Output   []byte
	ExitCode int // -1 when the process did not exit normally
	TimedOut bool
	Duration time.Duration
	Err      error // start failures and non-exit errors
}

// Executor runs commands.
type Executor interface {
	Run(ctx context.Context, c Command) Result
}

// EnvKeys are the parent variables Local passes to children by default: what
// the Go toolchain needs and nothing that commonly carries credentials. It
// mirrors sec.DefaultAllowlistEnvKeys plus the toolchain keys of
// toolchain/sandbox.
var EnvKeys = []string{
	"PATH", "HOME", "TMPDIR", "TMP", "TEMP", "LANG", "LC_ALL",
	"GOPATH", "GOCACHE", "GOMODCACHE", "GOTOOLCHAIN", "GOFLAGS", "GOPROXY", "GOWORK", "GOROOT",
	"GONOSUMDB", "GOPRIVATE", "GONOPROXY", "CGO_ENABLED", "GOOS", "GOARCH",
	"SYSTEMROOT", "COMSPEC", "PATHEXT", "USERPROFILE", "LOCALAPPDATA", "APPDATA",
}

// DefaultMaxOutput bounds captured output per command.
const DefaultMaxOutput = 4 << 20

// Local runs commands with os/exec: explicit argv, allowlisted environment,
// a deadline, and bounded output. It does not kill grandchildren on timeout;
// `go test -timeout` makes the test binary exit on its own, and drivers that
// need process-group termination should supply their own Executor.
type Local struct {
	Inherit   []string // nil means EnvKeys
	MaxOutput int      // 0 means DefaultMaxOutput
}

// Run implements Executor.
func (l Local) Run(ctx context.Context, c Command) Result {
	if len(c.Args) == 0 {
		return Result{ExitCode: -1, Err: errors.New("gotest: empty argv")}
	}
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(l.env(), c.Env...)
	cmd.WaitDelay = 5 * time.Second
	max := l.MaxOutput
	if max <= 0 {
		max = DefaultMaxOutput
	}
	out := &boundedBuffer{max: max}
	cmd.Stdout, cmd.Stderr = out, out
	start := time.Now()
	err := cmd.Run()
	r := Result{Output: out.Bytes(), ExitCode: -1, Duration: time.Since(start)}
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		r.TimedOut = true
	case err == nil:
		r.ExitCode = 0
	case errors.As(err, &exitErr) && exitErr.Exited():
		r.ExitCode = exitErr.ExitCode()
	default:
		r.Err = err
	}
	return r
}

func (l Local) env() []string {
	keys := l.Inherit
	if keys == nil {
		keys = EnvKeys
	}
	var env []string
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

type boundedBuffer struct {
	bytes.Buffer
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}

// BuildFailed reports whether go test output shows a compile or setup
// failure rather than a test failure.
func BuildFailed(out []byte) bool {
	s := string(out)
	return strings.Contains(s, "[build failed]") || strings.Contains(s, "[setup failed]")
}
