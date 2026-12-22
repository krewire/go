package docscheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// report collects executable-documentation results; TestMain writes it to
// $DOCSCHECK_REPORT when set.
var report = &Report{Toolchain: map[string]string{}}

// strict turns missing prerequisites into failures (release candidates).
func strict() bool { return os.Getenv("DOCSCHECK_STRICT") == "1" }

// sandboxEnv is the only environment executable docs see: an allowlist of
// toolchain variables plus a throwaway HOME. Tokens, cloud credentials, and
// any other variable of the caller are never passed through.
func sandboxEnv(t *testing.T, binDir string, extra ...string) []string {
	t.Helper()
	home := t.TempDir()
	path := "/usr/bin:/bin:/usr/sbin:/sbin"
	if goBin, err := exec.LookPath("go"); err == nil {
		path = filepath.Dir(goBin) + ":" + path
	}
	if binDir != "" {
		path = binDir + ":" + path
	}
	env := []string{"PATH=" + path, "HOME=" + home, "TMPDIR=" + home, "LANG=C", "NO_COLOR=1", "CI=1"}
	for _, k := range []string{"GOMODCACHE", "GOCACHE", "GOPROXY", "GOSUMDB", "GOTOOLCHAIN"} {
		if v := goEnv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return append(env, extra...)
}

func goEnv(key string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	out, err := exec.Command("go", "env", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// krewBinDir returns a directory whose "krew" is $KREW_BIN or the krew on
// PATH, or "" when none is available.
func krewBinDir(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("KREW_BIN")
	if bin == "" {
		bin, _ = exec.LookPath("krew")
	}
	if bin == "" {
		return ""
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		return ""
	}
	dir := t.TempDir()
	if err := os.Symlink(abs, filepath.Join(dir, "krew")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(abs, "version").CombinedOutput(); err == nil {
		report.mu.Lock()
		report.Toolchain["krew"] = strings.Join(strings.Fields(string(out)), " ")
		report.mu.Unlock()
	}
	return dir
}

// record adds a result, applying exceptions and strict mode, and reports
// test failures.
func record(t *testing.T, ex *Exceptions, check string, res Result, start time.Time) {
	t.Helper()
	res.Seconds = time.Since(start).Round(10 * time.Millisecond).Seconds()
	switch res.Status {
	case StatusFail:
		if ex.Allows(check, res.File, res.ID) {
			res.Status, res.Waiver = StatusExcepted, res.ID
			t.Logf("%s: excepted failure: %s", res.ID, res.Reason)
		} else {
			t.Errorf("%s (%s:%d): %s", res.ID, res.File, res.Line, res.Reason)
		}
	case StatusSkipped:
		if strict() {
			t.Errorf("%s: prerequisite missing in strict mode: %s", res.ID, res.Reason)
		} else {
			t.Logf("%s: skipped: %s", res.ID, res.Reason)
		}
	}
	report.Add(res)
}

func run(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out: %w", err)
	}
	return out.String(), err
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

func allSnippets(t *testing.T, root string) []Snippet {
	t.Helper()
	files, err := MarkdownFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	var out []Snippet
	ids := map[string]string{}
	for _, f := range files {
		if strings.HasPrefix(f, "templates/") {
			continue
		}
		snips, err := ParseSnippets(f, string(read(t, root, f)))
		if err != nil {
			t.Error(err)
			continue
		}
		for _, s := range snips {
			if s.ID != "" {
				if prev, dup := ids[s.ID]; dup && s.Session == "" {
					t.Errorf("%s:%d: snippet id %q already used in %s", f, s.Line, s.ID, prev)
				}
				ids[s.ID] = f
			}
			out = append(out, s)
		}
	}
	return out
}

// TestExecutableSnippets runs every docs:run session and compiles every
// docs:compile block.
func TestExecutableSnippets(t *testing.T) {
	if testing.Short() {
		t.Skip("executable documentation skipped in -short mode")
	}
	root, ex := repo(t)
	snips := allSnippets(t, root)
	sessions := map[string][]Snippet{}
	var order []string
	for _, s := range snips {
		switch s.Kind {
		case "compile":
			s := s
			t.Run("compile/"+s.ID, func(t *testing.T) { compileSnippet(t, root, ex, s) })
		case "run":
			key := s.Session
			if key == "" {
				key = s.ID
			}
			if _, ok := sessions[key]; !ok {
				order = append(order, key)
			}
			sessions[key] = append(sessions[key], s)
		}
	}
	for _, key := range order {
		blocks := sessions[key]
		t.Run("run/"+key, func(t *testing.T) { runSession(t, ex, key, blocks) })
	}
	t.Logf("%d marked snippets, %d run sessions", len(snips), len(order))
}

func runSession(t *testing.T, ex *Exceptions, id string, blocks []Snippet) {
	start := time.Now()
	res := Result{ID: "snippet/" + id, File: blocks[0].File, Line: blocks[0].Line, Kind: "run"}
	var script strings.Builder
	var timeout time.Duration
	needs := map[string]bool{}
	for _, b := range blocks {
		fmt.Fprintf(&script, "# %s:%d\n%s", b.File, b.Line, b.Body)
		timeout += b.Timeout()
		for _, r := range b.Requires() {
			needs[r] = true
		}
	}
	binDir := ""
	for r := range needs {
		switch {
		case r == "krew":
			if binDir = krewBinDir(t); binDir == "" {
				res.Status, res.Reason = StatusSkipped, "krew not available (set KREW_BIN)"
			}
		default:
			if _, err := exec.LookPath(r); err != nil {
				res.Status, res.Reason = StatusSkipped, r+" not on PATH"
			}
		}
	}
	if res.Status == "" {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		out, err := run(ctx, t.TempDir(), sandboxEnv(t, binDir, "GOWORK=off"), "bash", "-euo", "pipefail", "-c", script.String())
		res.Status = StatusPass
		if err != nil {
			res.Status, res.Reason = StatusFail, fmt.Sprintf("%v: %s", err, tail(out, 6))
		}
		for _, b := range blocks {
			if want := b.Attrs["expect"]; want != "" && err == nil && !strings.Contains(out, want) {
				res.Status, res.Reason = StatusFail, fmt.Sprintf("output lacks %q: %s", want, tail(out, 6))
			}
		}
	}
	record(t, ex, "snippet", res, start)
}

func compileSnippet(t *testing.T, root string, ex *Exceptions, s Snippet) {
	start := time.Now()
	res := Result{ID: "snippet/" + s.ID, File: s.File, Line: s.Line, Kind: "compile"}
	ws, err := LoadWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir()) // go compares real paths
	if err != nil {
		t.Fatal(err)
	}
	var work strings.Builder
	work.WriteString("go 1.27.3\n\nuse (\n\t./snippet\n")
	for _, u := range append(append([]string{}, ws.Core...), ws.Siblings...) {
		abs := filepath.Join(root, u)
		if _, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil {
			res.Status, res.Reason = StatusSkipped, "workspace member "+u+" not checked out"
			record(t, ex, "snippet", res, start)
			return
		}
		fmt.Fprintf(&work, "\t%s\n", abs)
	}
	work.WriteString(")\n")
	must(t, os.MkdirAll(filepath.Join(dir, "snippet"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "go.work"), []byte(work.String()), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "snippet", "go.mod"), []byte("module docsnippet\n\ngo 1.27.3\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "snippet", "main.go"), []byte(s.GoSource()), 0o644))
	ctx, cancel := context.WithTimeout(context.Background(), s.Timeout())
	defer cancel()
	env := sandboxEnv(t, "", "GOWORK="+filepath.Join(dir, "go.work"), "CGO_ENABLED=0", "GOFLAGS=-mod=readonly")
	out, err := run(ctx, filepath.Join(dir, "snippet"), env, "go", "vet", ".")
	res.Status = StatusPass
	if err != nil {
		res.Status, res.Reason = StatusFail, fmt.Sprintf("%v: %s", err, tail(out, 6))
	}
	record(t, ex, "snippet", res, start)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestWorkloadOnboarding exercises the critical krew paths from the
// onboarding guide and command reference in clean temp directories with
// GOWORK=off (a user's machine, not the contributor workspace): krew new and
// krew init for every workload kind, krew build, and test/vet/config/verify/
// add on a scaffolded project.
func TestWorkloadOnboarding(t *testing.T) {
	if testing.Short() {
		t.Skip("onboarding checks skipped in -short mode")
	}
	root, ex := repo(t)
	kinds, err := StringConsts(filepath.Join(root, "observability/telemetry/profile.go"), "Workload")
	if err != nil {
		t.Fatal(err)
	}
	binDir := krewBinDir(t)
	step := func(t *testing.T, id, doc string, fn func(env []string) (string, error)) {
		start := time.Now()
		res := Result{ID: "onboarding/" + id, File: doc, Kind: "onboarding"}
		if binDir == "" {
			res.Status, res.Reason = StatusSkipped, "krew not available (set KREW_BIN)"
		} else if out, err := fn(sandboxEnv(t, binDir, "GOWORK=off")); err != nil {
			res.Status, res.Reason = StatusFail, fmt.Sprintf("%v: %s", err, tail(out, 6))
		} else {
			res.Status = StatusPass
		}
		record(t, ex, "onboarding", res, start)
	}
	krew := func(ctx context.Context, dir string, env []string, args ...string) (string, error) {
		return run(ctx, dir, env, filepath.Join(binDir, "krew"), args...)
	}
	const workloadsDoc = "docs/workloads/index.md"
	for _, k := range kinds {
		k := k
		t.Run(k, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			dir := t.TempDir()
			step(t, k+"/new", workloadsDoc, func(env []string) (string, error) {
				return krew(ctx, dir, env, "new", "demo", "--"+k, "--no-input")
			})
			step(t, k+"/build", workloadsDoc, func(env []string) (string, error) {
				return krew(ctx, filepath.Join(dir, "demo"), env, "build")
			})
			initDir := filepath.Join(dir, "init")
			must(t, os.MkdirAll(initDir, 0o755))
			step(t, k+"/init", workloadsDoc, func(env []string) (string, error) {
				return krew(ctx, initDir, env, "init", "--"+k, "--no-input")
			})
		})
	}
	t.Run("workflow", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		dir := t.TempDir()
		proj := filepath.Join(dir, "svc")
		const commands = "docs/tools/krew/commands.md"
		step(t, "workflow/new-service", commands, func(env []string) (string, error) {
			return krew(ctx, dir, env, "new", "svc", "--service", "--no-input")
		})
		for _, args := range [][]string{{"test"}, {"vet"}, {"fmt"}, {"verify", "--json"}} {
			args := args
			step(t, "workflow/"+args[0], commands, func(env []string) (string, error) {
				return krew(ctx, proj, env, args...)
			})
		}
		step(t, "workflow/config-json", commands, func(env []string) (string, error) {
			out, err := krew(ctx, proj, env, "config", "--json")
			if err == nil && !json.Valid([]byte(out)) {
				err = errors.New("krew config --json did not print valid JSON")
			}
			return out, err
		})
		site := filepath.Join(dir, "site")
		step(t, "workflow/add-ui-component", commands, func(env []string) (string, error) {
			if out, err := krew(ctx, dir, env, "new", "site", "--site", "--no-input"); err != nil {
				return out, err
			}
			out, err := krew(ctx, site, env, "add", "ui/button")
			if err == nil {
				if _, serr := os.Stat(filepath.Join(site, "components", "Button.kiw")); serr != nil {
					err = errors.New("components/Button.kiw not created")
				}
			}
			return out, err
		})
	})
}
