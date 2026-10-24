package runner

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// BuildOptions configures a hermetic workload compilation.
type BuildOptions struct {
	SourceDir  string
	OutputDir  string
	BinaryName string
	TargetOS   string
	TargetArch string
	Env        map[string]string
	LogWriter  io.Writer
}

// BuildResult encapsulates the outcome of a runner execution.
type BuildResult struct {
	Success      bool
	BinaryPath   string
	Duration     time.Duration
	OutputLogs   string
	ErrorMessage string
}

// Builder compiles Go workloads into standalone executable binaries.
type Builder struct{}

// NewBuilder creates a new hermetic workload builder.
func NewBuilder() *Builder {
	return &Builder{}
}

// Build executes a CGO-free, hermetic Go build.
func (b *Builder) Build(ctx context.Context, opt BuildOptions) (*BuildResult, error) {
	start := time.Now()

	if opt.BinaryName == "" {
		opt.BinaryName = "app"
	}
	if opt.OutputDir == "" {
		opt.OutputDir = filepath.Join(opt.SourceDir, ".krewire", "dist")
	}
	if opt.TargetOS == "" {
		opt.TargetOS = "linux"
	}
	if opt.TargetArch == "" {
		opt.TargetArch = "amd64"
	}

	if err := os.MkdirAll(opt.OutputDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create output dir: %w", err)
	}

	targetBinary := filepath.Join(opt.OutputDir, opt.BinaryName)

	// Build arguments: static binary, stripped debug symbols for small RAM footprint
	args := []string{
		"build",
		"-trimpath",
		"-ldflags=-s -w",
		"-o", targetBinary,
		".",
	}

	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = opt.SourceDir

	// Enforce strict pure Go build
	env := os.Environ()
	env = append(env,
		"CGO_ENABLED=0",
		fmt.Sprintf("GOOS=%s", opt.TargetOS),
		fmt.Sprintf("GOARCH=%s", opt.TargetArch),
	)
	for k, v := range opt.Env {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = env

	var buf bytes.Buffer
	var multiOut io.Writer = &buf
	if opt.LogWriter != nil {
		multiOut = io.MultiWriter(&buf, opt.LogWriter)
	}
	cmd.Stdout = multiOut
	cmd.Stderr = multiOut

	err := cmd.Run()
	duration := time.Since(start)

	res := &BuildResult{
		Duration:   duration,
		OutputLogs: buf.String(),
	}

	if err != nil {
		res.Success = false
		res.ErrorMessage = err.Error()
		return res, nil
	}

	res.Success = true
	res.BinaryPath = targetBinary
	return res, nil
}
