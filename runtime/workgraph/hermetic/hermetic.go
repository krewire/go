// Package hermetic drives reproducible, CGO-free `go build` invocations over
// the content-addressable cache (contracts HERM-* in
// docs/foundation/runtime-contracts.md).
//
// A build's action key covers the Merkle root of the input tree, the exact
// argv, the pinned environment, and the toolchain version. A key hit restores
// the stored binary by hard link without invoking the compiler; a miss
// builds, stores, and restores. This is the engine behind
// `krew build --hermetic --cas --reproducible`.
package hermetic

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/runtime/workgraph/cas"
)

// KeySchema versions the build action key; bump on any key input change.
const KeySchema = "krew-hermetic-build/v1"

// Flags are the reproducibility flags applied to every build (HERM-2); the
// linker flags always start with -buildid= (see Args).
var Flags = []string{"-trimpath", "-buildvcs=false"}

// PassEnv is the allowlist of variables passed through from the caller
// (HERM-3). They locate caches and module sources but do not change output.
var PassEnv = []string{"PATH", "HOME", "USERPROFILE", "LOCALAPPDATA", "SYSTEMROOT", "GOCACHE", "GOMODCACHE", "GOPROXY", "GONOSUMDB", "GOPRIVATE", "GONOPROXY", "GOSUMDB", "TMPDIR", "TEMP", "TMP"}

// Platform is a cross-compilation target.
type Platform struct{ GOOS, GOARCH string }

func (p Platform) String() string { return p.GOOS + "/" + p.GOARCH }

// Matrix is the release cross-compilation matrix (Linux, macOS, Windows).
func Matrix() []Platform {
	return []Platform{
		{"linux", "amd64"}, {"linux", "arm64"},
		{"darwin", "amd64"}, {"darwin", "arm64"},
		{"windows", "amd64"}, {"windows", "arm64"},
	}
}

// Spec describes one build.
type Spec struct {
	// Dir is the hashed input tree and the working directory of `go build`:
	// a module root, or a workspace root when Workspace is set.
	Dir string
	// Package is the package pattern to build, relative to Dir (default ".").
	Package string
	Platform
	Tags    []string
	LDFlags []string // extra linker flags, e.g. -X main.version=1.2.3
	// Workspace keeps go.work resolution (GOWORK auto); otherwise GOWORK=off.
	Workspace bool
	// Inputs narrows the hashed input to these paths relative to Dir (for
	// example a module, its in-workspace dependency closure, and go.work),
	// so edits elsewhere in a monorepo keep the key. Empty means all of Dir.
	// The caller (workgraph) must list the full closure or restores go stale.
	Inputs []string
}

// Env returns the hermetic environment for p: the PassEnv subset of base
// plus pinned build variables (HERM-1).
func Env(base []string, p Platform, workspace bool) []string {
	var env []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		for _, allowed := range PassEnv {
			if strings.EqualFold(k, allowed) {
				env = append(env, kv)
				break
			}
		}
	}
	env = append(env, pinned(p, workspace)...)
	return env
}

// pinned are the output-affecting variables; they are part of the key.
func pinned(p Platform, workspace bool) []string {
	pins := []string{"CGO_ENABLED=0", "GOOS=" + p.GOOS, "GOARCH=" + p.GOARCH, "GOTOOLCHAIN=local", "GOFLAGS=", "GOEXPERIMENT="}
	if !workspace {
		pins = append(pins, "GOWORK=off")
	}
	sort.Strings(pins)
	return pins
}

// Args returns the `go build` argv (without the leading "go").
func Args(s Spec, out string) []string {
	args := []string{"build", "-o", out}
	args = append(args, Flags...)
	ld := append([]string{"-buildid="}, s.LDFlags...)
	args = append(args, "-ldflags="+strings.Join(ld, " "))
	if len(s.Tags) > 0 {
		args = append(args, "-tags="+strings.Join(s.Tags, ","))
	}
	pkg := s.Package
	if pkg == "" {
		pkg = "."
	}
	return append(args, pkg)
}

// Result reports a build.
type Result struct {
	Key      string
	Digest   cas.Digest
	Cached   bool
	Duration time.Duration
}

// Builder runs hermetic builds. Store may be nil to disable caching
// (every build compiles, for reproducibility checks).
type Builder struct {
	Store   *cas.Store
	Go      string   // go binary; default "go"
	BaseEnv []string // default os.Environ()

	mu        sync.Mutex
	goVersion map[string]string
}

func (b *Builder) goBin() string {
	if b.Go == "" {
		return "go"
	}
	return b.Go
}

func (b *Builder) env(s Spec) []string {
	base := b.BaseEnv
	if base == nil {
		base = os.Environ()
	}
	return Env(base, s.Platform, s.Workspace)
}

// GoVersion returns `go env GOVERSION` under the hermetic environment.
func (b *Builder) GoVersion(ctx context.Context, s Spec) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if v, ok := b.goVersion[s.Dir]; ok {
		return v, nil
	}
	cmd := exec.CommandContext(ctx, b.goBin(), "env", "GOVERSION")
	cmd.Dir, cmd.Env = s.Dir, b.env(s)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("hermetic: go env GOVERSION: %w", err)
	}
	if b.goVersion == nil {
		b.goVersion = map[string]string{}
	}
	v := strings.TrimSpace(string(out))
	b.goVersion[s.Dir] = v
	return v, nil
}

// Key computes the action key for s without building.
func (b *Builder) Key(ctx context.Context, s Spec) (string, error) {
	var root string
	if len(s.Inputs) == 0 {
		d, err := cas.HashTree(s.Dir)
		if err != nil {
			return "", err
		}
		root = string(d)
	} else {
		inputs := append([]string(nil), s.Inputs...)
		sort.Strings(inputs)
		var parts []string
		for _, in := range inputs {
			d, err := cas.HashPath(filepath.Join(s.Dir, filepath.FromSlash(in)))
			if err != nil {
				return "", err
			}
			parts = append(parts, filepath.ToSlash(in)+"="+string(d))
		}
		root = strings.Join(parts, "\n")
	}
	v, err := b.GoVersion(ctx, s)
	if err != nil {
		return "", err
	}
	argv := strings.Join(Args(s, "$OUT"), "\x00")
	return cas.Key(KeySchema, root, argv, strings.Join(pinned(s.Platform, s.Workspace), "\x00"), v), nil
}

// Build produces the binary for s at out, restoring it from the cache when
// the key is known.
func (b *Builder) Build(ctx context.Context, s Spec, out string) (Result, error) {
	start := time.Now()
	key, err := b.Key(ctx, s)
	if err != nil {
		return Result{}, err
	}
	res := Result{Key: key}
	if b.Store != nil {
		if a, err := b.Store.GetAction(key); err == nil && len(a.Outputs) == 1 {
			if err := b.Store.Restore(a.Outputs[0].Digest, out, true); err == nil {
				res.Digest, res.Cached, res.Duration = a.Outputs[0].Digest, true, time.Since(start)
				return res, nil
			}
		}
	}
	tmp, err := os.MkdirTemp("", "krew-hermetic-*")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(tmp)
	bin := filepath.Join(tmp, "out")
	cmd := exec.CommandContext(ctx, b.goBin(), Args(s, bin)...)
	cmd.Dir, cmd.Env = s.Dir, b.env(s)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return res, fmt.Errorf("hermetic: go build %s (%s): %w\n%s", s.Package, s.Platform, err, stderr.Bytes())
	}
	if b.Store == nil {
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return res, err
		}
		_ = os.Remove(out)
		if err := os.Rename(bin, out); err != nil {
			return res, err
		}
		res.Duration = time.Since(start)
		return res, nil
	}
	d, n, err := b.Store.PutFile(bin)
	if err != nil {
		return res, err
	}
	v, _ := b.GoVersion(ctx, s)
	a := &cas.Action{Key: key, Outputs: []cas.Output{{Name: filepath.Base(out), Digest: d, Size: n, Exec: true}},
		Meta: map[string]string{"go": v, "platform": s.Platform.String(), "package": s.Package}}
	if err := b.Store.PutAction(a); err != nil {
		return res, err
	}
	res.Digest = d
	err = b.Store.Restore(d, out, true)
	res.Duration = time.Since(start)
	return res, err
}
