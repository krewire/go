package workload

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/core/version"
)

// FixtureDir is the maintained fixture tree, relative to the checkout root.
const FixtureDir = "devtools/conformance/workload/testdata"

// TemplateDir holds the starter templates, relative to the checkout root.
const TemplateDir = "devtools/templates"

// Env is the checkout and toolchain under qualification.
type Env struct {
	Root        string            // checkout root holding go.work (or a single go.mod)
	Module      string            // module path of the root go.mod; empty in a workspace
	Modules     map[string]string // workspace module path -> absolute directory
	GoDirective string            // go directive from go.work (or go.mod)
	GoBin       string            // go tool used to build fixtures
	GoVersion   string
	Commit      string
	Dirty       bool
	// Maturity is the declared maturity per workload, parsed from
	// docs/workloads/maturity-matrix.md (the single source of truth).
	Maturity map[string]string
}

// Discover resolves the environment from a directory inside the checkout.
func Discover(dir string) (*Env, error) {
	root, err := findRoot(dir)
	if err != nil {
		return nil, err
	}
	env := &Env{Root: root, Commit: "unknown", Modules: map[string]string{}}
	if err := env.loadModules(); err != nil {
		return nil, err
	}
	if env.GoBin, err = exec.LookPath("go"); err != nil {
		return nil, fmt.Errorf("conformance: go tool not on PATH: %w", err)
	}
	if out, err := env.output(env.GoBin, "env", "GOVERSION"); err == nil {
		env.GoVersion = out
	}
	if out, err := env.output("git", "rev-parse", "HEAD"); err == nil {
		env.Commit = out
		st, _ := env.output("git", "status", "--porcelain")
		env.Dirty = st != ""
	}
	matrix, err := os.ReadFile(filepath.Join(root, "docs", "workloads", "maturity-matrix.md"))
	if err != nil {
		return nil, err
	}
	env.Maturity = ParseMaturity(string(matrix))
	return env, nil
}

var matrixRow = regexp.MustCompile("(?m)^\\| \\*\\*`([a-z]+)`\\*\\* \\| \\*\\*([A-Za-z]+)\\*\\* \\|")

// ParseMaturity extracts workload -> declared maturity from the matrix table.
func ParseMaturity(doc string) map[string]string {
	m := map[string]string{}
	for _, g := range matrixRow.FindAllStringSubmatch(doc, -1) {
		m[g[1]] = g[2]
	}
	return m
}

func (e *Env) output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = e.Root
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// buildEnv is the hermetic fixture build environment: no workspace, pure Go,
// module graph resolved from the module cache/proxy configured by the caller.
func (e *Env) buildEnv() []string {
	return append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOFLAGS=-mod=mod")
}

// loadModules reads the workspace (go.work and the go.mod of every module it
// uses) or, outside a workspace, the single root go.mod.
func (e *Env) loadModules() error {
	work, err := os.ReadFile(filepath.Join(e.Root, "go.work"))
	if errors.Is(err, os.ErrNotExist) {
		gomod, err := os.ReadFile(filepath.Join(e.Root, "go.mod"))
		if err != nil {
			return err
		}
		e.Module = directive(gomod, "module")
		e.GoDirective = directive(gomod, "go")
		if e.Module == "" || e.GoDirective == "" {
			return fmt.Errorf("conformance: go.mod at %s lacks module/go directive", e.Root)
		}
		e.Modules[e.Module] = e.Root
		return nil
	}
	if err != nil {
		return err
	}
	e.GoDirective = directive(work, "go")
	for _, dir := range workspaceUses(work) {
		abs := filepath.Join(e.Root, filepath.FromSlash(dir))
		gomod, err := os.ReadFile(filepath.Join(abs, "go.mod"))
		if err != nil {
			return err
		}
		if path := directive(gomod, "module"); path != "" {
			e.Modules[path] = abs
		}
	}
	if e.GoDirective == "" || len(e.Modules) == 0 {
		return fmt.Errorf("conformance: go.work at %s lacks go directive or modules", e.Root)
	}
	return nil
}

// workspaceUses returns the directories named by the use directives of a
// go.work file, in both the single-line and the block form.
func workspaceUses(work []byte) []string {
	var dirs []string
	block := false
	for _, line := range strings.Split(string(work), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case block && line == ")":
			block = false
		case block && line != "" && !strings.HasPrefix(line, "//"):
			dirs = append(dirs, strings.Trim(line, `"`))
		case line == "use (":
			block = true
		case strings.HasPrefix(line, "use "):
			dirs = append(dirs, strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "use ")), `"`))
		}
	}
	return dirs
}

// findRoot returns the nearest directory at or above dir holding go.work, or
// else the nearest holding go.mod (a single-module checkout).
func findRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	modRoot := ""
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.work")); err == nil {
			return d, nil
		}
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil && modRoot == "" {
			modRoot = d
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	if modRoot == "" {
		return "", fmt.Errorf("conformance: no go.work or go.mod above %s", dir)
	}
	return modRoot, nil
}

func directive(gomod []byte, key string) string {
	for _, line := range strings.Split(string(gomod), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), key+" "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// Options tunes a qualification run.
type Options struct {
	// Workloads restricts the run; empty means all eight.
	Workloads []string
	// Parallel bounds concurrent fixtures; <= 0 picks min(4, NumCPU).
	Parallel int
	// Timeout bounds each workload fixture.
	Timeout time.Duration
	// TempDir is where clean fixture directories are created.
	TempDir string
}

// Run qualifies the selected workloads and returns the finalized report.
func Run(ctx context.Context, env *Env, opts Options) (*Report, error) {
	names := opts.Workloads
	if len(names) == 0 {
		names = Workloads
	}
	for _, n := range names {
		if _, ok := fixtures[n]; !ok {
			return nil, fmt.Errorf("conformance: unknown workload %q (want one of %s)", n, strings.Join(Workloads, ", "))
		}
	}
	if opts.Parallel <= 0 {
		opts.Parallel = min(4, runtime.NumCPU())
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Minute
	}
	start := time.Now()
	rep := &Report{
		APIVersion: APIVersion, Kind: KindReport,
		Commit: env.Commit, Dirty: env.Dirty, Module: env.Module,
		Version:   version.Build().String(),
		Toolchain: Toolchain{Go: env.GoVersion, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, CGO: "0"},
		StartedAt: start.UTC().Format(time.RFC3339),
	}
	results := make([]WorkloadResult, len(names))
	sem := make(chan struct{}, opts.Parallel)
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = qualify(ctx, env, n, opts)
		}()
	}
	wg.Wait()
	rep.Workloads = results
	rep.AIWorkflow = aiWorkflowSection(ctx, env, opts.TempDir)
	rep.DurationMs = time.Since(start).Milliseconds()
	rep.Finalize()
	return rep, nil
}

// qualify runs one workload fixture in its own clean temporary directory.
func qualify(ctx context.Context, env *Env, name string, opts Options) WorkloadResult {
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	start := time.Now()
	res := WorkloadResult{Workload: name, Fixture: FixtureDir + "/" + name, DeclaredMaturity: env.Maturity[name]}
	dir, err := os.MkdirTemp(opts.TempDir, "kwconf-"+name+"-")
	r := &run{env: env, ctx: ctx, dir: dir, res: &res}
	if err != nil {
		r.gate("scaffold", "CUSTOM", "create clean fixture directory", "mkdtemp", func() (string, error) { return "", err })
	} else {
		defer os.RemoveAll(dir)
		fixtures[name](r)
	}
	res.DurationMs = time.Since(start).Milliseconds()
	classify(&res)
	return res
}
