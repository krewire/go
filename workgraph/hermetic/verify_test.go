package hermetic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/workgraph/cas"
)

// serverMain is a realistic program (net/http, TLS, JSON, embed) used for
// the reproducibility check (#174).
const serverMain = `package main

import (
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
)

//go:embed greeting.txt
var greeting string

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"greeting": greeting})
	})
	fmt.Println(tls.VersionName(tls.VersionTLS13))
}
`

func writeServer(t testing.TB, dir string) {
	t.Helper()
	files := map[string]string{"go.mod": "module example.com/server\n\ngo 1.22\n", "main.go": serverMain, "greeting.txt": "hello"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func fileSum(t testing.TB, p string) string {
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// TestReproducible50Builds compiles the same source tree 50 times, each from
// a different absolute path, plus twice with an empty GOCACHE, and requires
// byte-identical binaries (HERM-4).
func TestReproducible50Builds(t *testing.T) {
	if testing.Short() {
		t.Skip("50 compilations")
	}
	needGo(t)
	ctx := context.Background()
	sums := map[string]int{}
	var total time.Duration
	for i := range 50 {
		dir := filepath.Join(t.TempDir(), fmt.Sprintf("checkout-%02d", i))
		os.MkdirAll(dir, 0o755)
		writeServer(t, dir)
		out := filepath.Join(dir, "bin", "server")
		r, err := (&Builder{}).Build(ctx, Spec{Dir: dir, Platform: host()}, out)
		if err != nil {
			t.Fatal(err)
		}
		total += r.Duration
		sums[fileSum(t, out)]++
	}
	for i := range 2 {
		dir := t.TempDir()
		writeServer(t, dir)
		env := append(os.Environ(), "GOCACHE="+t.TempDir())
		out := filepath.Join(dir, "server")
		begin := time.Now()
		if _, err := (&Builder{BaseEnv: env}).Build(ctx, Spec{Dir: dir, Platform: host()}, out); err != nil {
			t.Fatal(err)
		}
		t.Logf("cold-cache build %d: %s", i+1, time.Since(begin).Round(time.Millisecond))
		sums[fileSum(t, out)]++
	}
	t.Logf("52 builds (50 warm, avg %s; 2 cold GOCACHE): distinct checksums=%d %v",
		(total / 50).Round(time.Millisecond), len(sums), sums)
	if len(sums) != 1 {
		t.Fatalf("builds are not reproducible: %v", sums)
	}
}

// TestIncrementalHitRate builds a 12-app workspace (apps import one of 3
// libraries), then applies 10 edits and rebuilds everything after each,
// keying every app on its own module, its library, and go.work.
func TestIncrementalHitRate(t *testing.T) {
	if testing.Short() {
		t.Skip("120+ builds")
	}
	needGo(t)
	ctx := context.Background()
	root := t.TempDir()
	use := []string{}
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for l := range 3 {
		write(fmt.Sprintf("lib%d/go.mod", l), fmt.Sprintf("module example.com/lib%d\n\ngo 1.22\n", l))
		write(fmt.Sprintf("lib%d/lib.go", l), fmt.Sprintf("package lib%d\n\nfunc Name() string { return \"lib%d\" }\n", l, l))
		use = append(use, fmt.Sprintf("./lib%d", l))
	}
	const apps = 12
	for a := range apps {
		l := a % 3
		write(fmt.Sprintf("app%d/go.mod", a), fmt.Sprintf("module example.com/app%d\n\ngo 1.22\n\nrequire example.com/lib%d v0.0.0\n", a, l))
		write(fmt.Sprintf("app%d/main.go", a), fmt.Sprintf("package main\n\nimport \"example.com/lib%d\"\n\nfunc main() { println(lib%d.Name(), %d) }\n", l, l, a))
		use = append(use, fmt.Sprintf("./app%d", a))
	}
	write("go.work", "go 1.22\n\nuse (\n\t"+strings.Join(use, "\n\t")+"\n)\n")
	store, _ := cas.Open(filepath.Join(root, ".krew", "cache"))
	b := &Builder{Store: store}
	buildAll := func() {
		for a := range apps {
			s := Spec{Dir: root, Package: fmt.Sprintf("./app%d", a), Platform: host(), Workspace: true,
				Inputs: []string{fmt.Sprintf("app%d", a), fmt.Sprintf("lib%d", a%3), "go.work"}}
			if _, err := b.Build(ctx, s, filepath.Join(root, "bin", fmt.Sprintf("app%d", a))); err != nil {
				t.Fatal(err)
			}
		}
	}
	buildAll()
	coldHits, coldMisses := store.HitRate()
	// Edit sequence: 8 single-app edits and 2 shared-library edits.
	edits := []string{"app0", "app5", "lib1", "app7", "app2", "app11", "lib0", "app3", "app9", "app4"}
	for i, e := range edits {
		file := "main.go"
		if strings.HasPrefix(e, "lib") {
			file = "lib.go"
		}
		p := filepath.Join(root, e, file)
		data, _ := os.ReadFile(p)
		os.WriteFile(p, append(data, []byte(fmt.Sprintf("\n// edit %d\n", i))...), 0o644)
		buildAll()
	}
	hits, misses := store.HitRate()
	hits, misses = hits-coldHits, misses-coldMisses
	rate := float64(hits) / float64(hits+misses)
	t.Logf("incremental rounds=%d builds=%d hits=%d misses=%d hit-rate=%.1f%%", len(edits), hits+misses, hits, misses, 100*rate)
	if rate < 0.85 {
		t.Fatalf("hit rate %.1f%% < 85%%", 100*rate)
	}
}

// TestParityDigests writes the SHA-256 of the reference program for every
// Matrix platform to $KREWIRE_PARITY_OUT. The daily reproducibility workflow
// runs it on Linux, macOS and Windows hosts and requires identical files.
func TestParityDigests(t *testing.T) {
	path := os.Getenv("KREWIRE_PARITY_OUT")
	if path == "" {
		t.Skip("set KREWIRE_PARITY_OUT to write cross-host parity digests")
	}
	needGo(t)
	dir := t.TempDir()
	writeServer(t, dir)
	arts, err := (&Builder{}).BuildMatrix(context.Background(), Spec{Dir: dir}, t.TempDir(), "server", nil)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, a := range arts {
		lines = append(lines, a.Platform.String()+" "+fileSum(t, a.Path))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}
