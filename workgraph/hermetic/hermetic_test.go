package hermetic

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/krewire/krewire/workgraph/cas"
)

// writeModule writes a minimal module into a fresh directory.
func writeModule(t testing.TB, msg string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":  "module example.com/hello\n\ngo 1.22\n",
		"main.go": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"" + msg + "\") }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func needGo(t testing.TB) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
}

func host() Platform { return Platform{runtime.GOOS, runtime.GOARCH} }

func TestBuildIsPathIndependentAndCached(t *testing.T) {
	needGo(t)
	ctx := context.Background()
	store, _ := cas.Open(t.TempDir())
	b := &Builder{Store: store}
	out := filepath.Join(t.TempDir(), "hello")
	r1, err := b.Build(ctx, Spec{Dir: writeModule(t, "hi"), Platform: host()}, out)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Cached {
		t.Fatal("first build reported cached")
	}
	r2, err := b.Build(ctx, Spec{Dir: writeModule(t, "hi"), Platform: host()}, out)
	if err != nil || !r2.Cached || r2.Key != r1.Key || r2.Digest != r1.Digest {
		t.Fatalf("second build: %+v %v", r2, err)
	}
	if got, _ := exec.Command(out).Output(); string(got) != "hi\n" {
		t.Fatalf("restored binary printed %q", got)
	}
	r3, err := b.Build(ctx, Spec{Dir: writeModule(t, "bye"), Platform: host()}, out)
	if err != nil || r3.Cached || r3.Key == r1.Key {
		t.Fatalf("changed source: %+v %v", r3, err)
	}
	// Uncached rebuild of the same source in a different path is identical.
	nb := &Builder{}
	other := filepath.Join(t.TempDir(), "hello")
	if _, err := nb.Build(ctx, Spec{Dir: writeModule(t, "hi"), Platform: host()}, other); err != nil {
		t.Fatal(err)
	}
	d, _, _ := store.PutFile(other)
	if d != r1.Digest {
		t.Fatalf("not reproducible: %s vs %s", d, r1.Digest)
	}
}

func TestEnvIsAllowlisted(t *testing.T) {
	env := Env([]string{"PATH=/bin", "CGO_ENABLED=1", "GOFLAGS=-race", "SECRET=x", "GOAMD64=v3"}, Platform{"linux", "amd64"}, false)
	got := map[string]bool{}
	for _, kv := range env {
		got[kv] = true
	}
	for _, want := range []string{"PATH=/bin", "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local"} {
		if !got[want] {
			t.Errorf("missing %s in %v", want, env)
		}
	}
	for _, bad := range []string{"CGO_ENABLED=1", "GOFLAGS=-race", "SECRET=x", "GOAMD64=v3"} {
		if got[bad] {
			t.Errorf("leaked %s", bad)
		}
	}
}

func TestCrossCompiledBinariesLinkOnlySystemLibraries(t *testing.T) {
	needGo(t)
	dir := writeModule(t, "static")
	for _, p := range []Platform{{"linux", "arm64"}, {"linux", "amd64"}, {"windows", "amd64"}, {runtime.GOOS, runtime.GOARCH}} {
		out := filepath.Join(t.TempDir(), "bin")
		if _, err := (&Builder{}).Build(context.Background(), Spec{Dir: dir, Platform: p}, out); err != nil {
			t.Fatal(err)
		}
		l, err := Inspect(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckStatic(out); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		t.Logf("%s: format=%s interp=%q libs=%v", p, l.Format, l.Interp, l.Libraries)
	}
}

func TestBuildMatrix(t *testing.T) {
	if testing.Short() {
		t.Skip("six cross-compilations")
	}
	needGo(t)
	store, _ := cas.Open(t.TempDir())
	b := &Builder{Store: store}
	arts, err := b.BuildMatrix(context.Background(), Spec{Dir: writeModule(t, "m")}, t.TempDir(), "krew", nil)
	if err != nil || len(arts) != len(Matrix()) {
		t.Fatalf("%d artifacts: %v", len(arts), err)
	}
	for _, a := range arts {
		t.Logf("%-14s %-5s cached=%v interp=%q libs=%v %s", a.Platform, a.Linkage.Format, a.Result.Cached, a.Linkage.Interp, a.Linkage.Libraries, filepath.Base(a.Path))
	}
	again, err := b.BuildMatrix(context.Background(), Spec{Dir: writeModule(t, "m")}, t.TempDir(), "krew", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range again {
		if !a.Result.Cached {
			t.Fatalf("%s not restored from CAS", a.Platform)
		}
	}
}
