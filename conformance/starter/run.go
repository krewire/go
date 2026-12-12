package starter

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/krewire/krewire/model"
	"github.com/krewire/krewire/templates"
)

// Project is the name and module path of the generated project.
const (
	Project = "conformance-store"
	module  = "example.com/" + Project
)

// Options configures Run.
type Options struct {
	// Sources are the git checkouts by name: "krewire" (required), and the
	// siblings "ui" and "hub" its modules depend on. Only committed files
	// are used.
	Sources map[string]string
	// Starter defaults to templates.Store.
	Starter string
	// Dir is an empty working directory.
	Dir string
	// Mutate changes the generated project before it is committed, and Build
	// replaces the build command. Both exist to prove that the gates fail.
	Mutate func(project string) error
	Build  []string
}

type run struct {
	ctx     context.Context
	o       Options
	rep     *Report
	blocked bool

	exports, project, clone, out string
	files                        []string
	resolveEnv, offlineEnv       []string
}

// Run qualifies a starter. Business failures are in the Report; the error is
// for an unusable environment only.
func Run(ctx context.Context, o Options) (*Report, error) {
	if o.Starter == "" {
		o.Starter = templates.Store
	}
	if o.Sources["krewire"] == "" || o.Dir == "" {
		return nil, errors.New("starter: Sources[\"krewire\"] and Dir are required")
	}
	start := time.Now()
	r := &run{ctx: ctx, o: o, exports: filepath.Join(o.Dir, "src"), project: filepath.Join(o.Dir, "generated"),
		clone: filepath.Join(o.Dir, "clone"), rep: &Report{APIVersion: APIVersion, Kind: KindReport, Starter: o.Starter,
			Sources: map[string]Source{}, StartedAt: start.UTC().Format(time.RFC3339), Artifacts: []Artifact{},
			Toolchain: Toolchain{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, CGO: "0"}}}
	r.out = filepath.Join(r.clone, "bin")
	if err := r.environment(); err != nil {
		return nil, err
	}
	r.generate()
	r.build()
	r.smoke()
	r.rep.Verified, r.rep.Summary = model.EvaluateTaskVerification(r.rep.Gates)
	r.rep.DurationMs = time.Since(start).Milliseconds()
	return r.rep, nil
}

func (r *run) environment() error {
	out, err := exec.CommandContext(r.ctx, "go", "env", "GOVERSION", "GOMODCACHE", "GOPROXY").Output()
	if err != nil {
		return fmt.Errorf("starter: go tool: %w", err)
	}
	v := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(v) != 3 {
		return fmt.Errorf("starter: unexpected go env output %q", out)
	}
	r.rep.Toolchain.Go = v[0]
	base := append(slices.DeleteFunc(os.Environ(), func(s string) bool {
		k, _, _ := strings.Cut(s, "=")
		return slices.Contains([]string{"GOFLAGS", "GOPROXY", "GOWORK", "CGO_ENABLED"}, k) || strings.HasSuffix(strings.ToUpper(k), "_PROXY")
	}), "GOWORK=off", "CGO_ENABLED=0")
	// Generating a project may download modules; the local cache is tried
	// first, so a warm machine needs no network here either.
	cache := "file://" + filepath.ToSlash(filepath.Join(v[1], "cache", "download"))
	if !strings.HasPrefix(cache, "file:///") {
		cache = strings.Replace(cache, "file://", "file:///", 1)
	}
	r.resolveEnv = append(slices.Clone(base), "GOFLAGS=-mod=mod", "GOPROXY="+cache+","+v[2])
	// From the clone on there is no network: module downloads are off and
	// every proxy-aware client is sent to a closed port.
	const closed = "http://127.0.0.1:9"
	r.offlineEnv = append(base, "GOFLAGS=-mod=readonly", "GOPROXY=off", "HTTP_PROXY="+closed, "HTTPS_PROXY="+closed,
		"NO_PROXY=localhost,127.0.0.1")
	return nil
}

// gate runs one step and records it. After a failure every later gate is
// recorded as blocked and not run.
func (r *run) gate(id string, typ model.QualityGateType, desc, command string, fn func() (string, error)) {
	g := model.VerificationEvidence{GateID: r.o.Starter + "." + id, Type: typ, Description: desc, Command: command, Required: true}
	if r.blocked {
		g.Status, g.Output = model.GateBlocked, "an earlier gate failed"
	} else {
		start := time.Now()
		out, err := fn()
		g.DurationMs = time.Since(start).Milliseconds()
		g.Status, g.Output = model.GatePassed, bound(out)
		if err != nil {
			r.blocked = true
			g.Status, g.ExitCode, g.Output = model.GateFailed, 1, bound(strings.TrimSpace(err.Error()+"\n"+out))
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				g.ExitCode = exit.ExitCode()
			}
		}
	}
	g.EvidenceHash = g.ComputeHash(r.rep.Sources["krewire"].Commit)
	r.rep.Gates = append(r.rep.Gates, g)
}

func bound(s string) string {
	const limit = 4000
	if len(s) > limit {
		return "…" + strings.ToValidUTF8(s[len(s)-limit:], "")
	}
	return s
}

// exec runs a command in dir and returns its combined output.
func (r *run) exec(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(r.ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *run) generate() {
	r.gate("export", model.GateTypeCustom, "export the committed sources, not the working tree", "git archive HEAD", func() (string, error) {
		for name, repo := range r.o.Sources {
			src, err := export(r.ctx, repo, filepath.Join(r.exports, name))
			if err != nil {
				return "", fmt.Errorf("%s: %w", name, err)
			}
			r.rep.Sources[name] = src
		}
		return "", nil
	})
	r.gate("scaffold", model.GateTypeCustom, "render the starter from the export", "templates.Render", func() (string, error) {
		src := os.DirFS(filepath.Join(r.exports, "krewire", "templates", "new", r.o.Starter))
		files, err := templates.Render(src, r.project, templates.Data{Name: Project, Module: module})
		if err != nil || r.o.Mutate == nil {
			return strings.Join(files, "\n"), err
		}
		return strings.Join(files, "\n"), r.o.Mutate(r.project)
	})
	r.gate("secrets", model.GateTypeSecurity, "no credentials; sample configuration uses sandbox placeholders", "LintSecrets", func() (string, error) {
		return "", LintSecrets(r.project)
	})
	r.gate("ignore", model.GateTypeStatic, "ignore rules are anchored and drop no source path", "git check-ignore --no-index", func() (string, error) {
		if out, err := r.exec(r.project, gitEnv(), "git", "init", "-q", "-b", "main"); err != nil {
			return out, err
		}
		return "", LintIgnore(r.ctx, r.project)
	})
	r.gate("resolve", model.GateTypeCustom, "resolve dependencies against the exported sources", "go mod tidy", r.resolve)
	r.gate("clone", model.GateTypeCustom, "commit to a fresh repository and clone it", "git clone", func() (string, error) {
		var err error
		if r.files, err = tree(r.project); err != nil {
			return "", err
		}
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "Initial commit"}, {"clone", "-q", "--no-local", r.project, r.clone}} {
			if out, err := r.exec(r.project, gitEnv(), "git", args...); err != nil {
				return out, err
			}
		}
		got, err := tree(r.clone)
		if err != nil {
			return "", err
		}
		if !slices.Equal(got, r.files) {
			missing := slices.DeleteFunc(slices.Clone(r.files), func(p string) bool { return slices.Contains(got, p) })
			return "", fmt.Errorf("the clone misses generated paths: %s", strings.Join(missing, ", "))
		}
		return fmt.Sprintf("%d paths", len(got)), nil
	})
}

// resolve points the project at the exported modules, because they are not
// published under a version yet, and tidies it.
func (r *run) resolve() (string, error) {
	args := []string{"mod", "edit"}
	for name, prefix := range map[string]string{"krewire": "github.com/krewire/krewire/", "ui": "github.com/krewire/ui/", "hub": "github.com/krewire/hub/"} {
		mods, _ := filepath.Glob(filepath.Join(r.exports, name, "*", "go.mod"))
		for _, m := range mods {
			dir := filepath.Dir(m)
			args = append(args, "-replace="+prefix+filepath.Base(dir)+"="+dir)
		}
	}
	if out, err := r.exec(r.project, r.resolveEnv, "go", args...); err != nil {
		return out, err
	}
	// Known checksums come from the exported sources.
	var sums bytes.Buffer
	for _, pattern := range []string{"go.work.sum", "*/go.sum"} {
		names, _ := filepath.Glob(filepath.Join(r.exports, "krewire", pattern))
		for _, n := range names {
			b, err := os.ReadFile(n)
			if err != nil {
				return "", err
			}
			sums.Write(append(bytes.TrimSpace(b), '\n'))
		}
	}
	if err := os.WriteFile(filepath.Join(r.project, "go.sum"), sums.Bytes(), 0o644); err != nil {
		return "", err
	}
	return r.exec(r.project, r.resolveEnv, "go", "mod", "tidy")
}

func (r *run) build() {
	command := r.o.Build
	if len(command) == 0 {
		command = []string{"go", "build", "-trimpath", "-o", r.out + string(filepath.Separator), "."}
	}
	r.gate("build", model.GateTypeBuild, "CGO-free build of the clone without network", "CGO_ENABLED=0 go build -trimpath", func() (string, error) {
		return r.exec(r.clone, r.offlineEnv, command[0], command[1:]...)
	})
	r.gate("artifacts", model.GateTypeBuild, "the build output exists and is not empty", "Artifacts", func() (string, error) {
		a, err := Artifacts(r.out)
		if err == nil {
			r.rep.Artifacts = a
		}
		return "", err
	})
	r.gate("format", model.GateTypeFormat, "gofmt reports no file", "gofmt -l .", func() (string, error) {
		out, err := r.exec(r.clone, r.offlineEnv, "gofmt", "-l", ".")
		if err == nil && strings.TrimSpace(out) != "" {
			err = errors.New("unformatted files")
		}
		return out, err
	})
	r.gate("vet", model.GateTypeStatic, "static analysis", "go vet ./...", func() (string, error) {
		return r.exec(r.clone, r.offlineEnv, "go", "vet", "./...")
	})
	r.gate("test", model.GateTypeTest, "the starter's own tests", "go test ./...", func() (string, error) {
		return r.exec(r.clone, r.offlineEnv, "go", "test", "./...")
	})
}

// export writes the files committed at HEAD of repo to dst.
func export(ctx context.Context, repo, dst string) (Source, error) {
	git := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.Env = repo, gitEnv()
		return cmd.Output()
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return Source{}, fmt.Errorf("%s is not a git checkout: %w", repo, err)
	}
	status, err := git("status", "--porcelain")
	if err != nil {
		return Source{}, err
	}
	src := Source{Commit: strings.TrimSpace(string(head)), Dirty: len(bytes.TrimSpace(status)) > 0}
	archive, err := git("archive", "--format=tar", src.Commit)
	if err != nil {
		return Source{}, err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return Source{}, err
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		return Source{}, err
	}
	defer root.Close()
	for tr := tar.NewReader(bytes.NewReader(archive)); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return src, nil
		}
		if err != nil {
			return Source{}, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(strings.TrimSuffix(h.Name, "/"), 0o755)
		case tar.TypeReg:
			var b []byte
			if b, err = io.ReadAll(tr); err == nil {
				err = root.WriteFile(h.Name, b, 0o644)
			}
		}
		if err != nil {
			return Source{}, err
		}
	}
}
