// Package process provides a fluent wrapper around os/exec with timeout,
// directory/env configuration, and a FakeRunner for unit testing.
package process

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Result holds the outcome of an executed process.
type Result struct {
	Command  string
	Args     []string
	ExitCode int
	Stdout   string
	Stderr   string
}

// OK reports whether the process exited with code 0.
func (r Result) OK() bool { return r.ExitCode == 0 }

// Runner executes external commands (or stubs in tests).
type Runner struct {
	fake *FakeRunner
}

// NewRunner constructs a real OS process Runner.
func NewRunner() *Runner { return &Runner{} }

// NewFake creates a Runner backed by a FakeRunner for testing.
func NewFake() (*Runner, *FakeRunner) {
	f := &FakeRunner{}
	return &Runner{fake: f}, f
}

// Command builds an external process invocation.
type Command struct {
	runner  *Runner
	name    string
	args    []string
	dir     string
	env     []string
	timeout time.Duration
}

// Command starts a new fluent Command builder.
func (r *Runner) Command(name string, args ...string) *Command {
	return &Command{
		runner: r,
		name:   name,
		args:   args,
	}
}

// In sets the working directory.
func (c *Command) In(dir string) *Command { c.dir = dir; return c }

// Env appends KEY=VALUE environment variables.
func (c *Command) Env(kv ...string) *Command { c.env = append(c.env, kv...); return c }

// Timeout sets a maximum execution duration.
func (c *Command) Timeout(d time.Duration) *Command { c.timeout = d; return c }

// Run executes the command and captures stdout, stderr, and exit code.
func (c *Command) Run(ctx context.Context) (Result, error) {
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	if c.runner != nil && c.runner.fake != nil {
		return c.runner.fake.run(c.name, c.args)
	}

	cmd := exec.CommandContext(ctx, c.name, c.args...)
	cmd.Dir = c.dir
	if len(c.env) > 0 {
		cmd.Env = append(cmd.Environ(), c.env...)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{
		Command: c.name,
		Args:    append([]string(nil), c.args...),
		Stdout:  stdout.String(),
		Stderr:  stderr.String(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
	}
	return res, err
}

// FakeRunner stubs and records process executions for tests.
type FakeRunner struct {
	mu       sync.Mutex
	stubs    []fakeStub
	recorded []Result
}

type fakeStub struct {
	prefix string
	res    Result
	err    error
}

// Stub registers a fake Result for commands whose "name args..." start with prefix.
func (f *FakeRunner) Stub(prefix string, exitCode int, stdout, stderr string) {
	f.mu.Lock()
	var err error
	if exitCode != 0 {
		err = errors.New("process: fake non-zero exit")
	}
	f.stubs = append(f.stubs, fakeStub{
		prefix: prefix,
		res:    Result{ExitCode: exitCode, Stdout: stdout, Stderr: stderr},
		err:    err,
	})
	f.mu.Unlock()
}

// Ran reports whether a command matching prefix was executed.
func (f *FakeRunner) Ran(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.recorded {
		full := strings.TrimSpace(r.Command + " " + strings.Join(r.Args, " "))
		if strings.HasPrefix(full, prefix) {
			return true
		}
	}
	return false
}

func (f *FakeRunner) run(name string, args []string) (Result, error) {
	full := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.stubs {
		if s.prefix == "" || strings.HasPrefix(full, s.prefix) {
			res := s.res
			res.Command = name
			res.Args = append([]string(nil), args...)
			f.recorded = append(f.recorded, res)
			return res, s.err
		}
	}
	res := Result{Command: name, Args: append([]string(nil), args...), ExitCode: 0}
	f.recorded = append(f.recorded, res)
	return res, nil
}
