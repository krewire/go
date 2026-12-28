// Command archcheck enforces the architecture contract and dependency policy
// (internal/devtools/conformance/architecture.json, docs/foundation/dependency-policy.md)
// over the Go workspace without `go test`. From the repository root:
//
//	go run ./internal/devtools/conformance/cmd/archcheck [-root DIR] [-contract FILE] [-format text|json] [-cache FILE] [-repeat N]
//
// Every finding names the importing package, the imported package (or
// required module), the rule ID, and a fix. Exit codes: 0 clean, 1 blocking
// findings, 2 usage/contract/I/O error.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"pkg.krewire.com/go/internal/devtools/conformance/archcheck"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("archcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "core repository root (default: nearest directory with go.work)")
	contract := fs.String("contract", "", "contract file (default: <root>/"+archcheck.DefaultContractPath+")")
	format := fs.String("format", "text", "output format: text or json")
	cache := fs.String("cache", "", "incremental cache file (empty: full scan)")
	repeat := fs.Int("repeat", 0, "measure N scans and print p50/p95 latency and allocations instead of findings")
	budget := fs.Duration("latency-budget", 0, "warn (GitHub annotation in Actions) when a scan exceeds this duration; does not change the exit code")
	syncDoc := fs.String("sync-doc", "", "check that FILE's archcontract:layers block equals the contract rendering (living document sync) and exit")
	if err := fs.Parse(args); err != nil {
		return archcheck.ExitError
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "archcheck: unknown -format %q\n", *format)
		return archcheck.ExitError
	}
	if *root == "" {
		r, err := findRoot()
		if err != nil {
			fmt.Fprintln(stderr, "archcheck:", err)
			return archcheck.ExitError
		}
		*root = r
	}
	if *contract == "" {
		*contract = filepath.Join(*root, archcheck.DefaultContractPath)
	}
	c, err := archcheck.LoadContract(*contract)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return archcheck.ExitError
	}
	if *syncDoc != "" {
		return checkDoc(c, *syncDoc, stdout, stderr)
	}
	if *repeat > 0 {
		return measure(c, *root, *cache, *repeat, stdout, stderr)
	}
	start := time.Now()
	rep, err := c.Scan(*root, archcheck.Options{CachePath: *cache})
	if err != nil {
		fmt.Fprintln(stderr, "archcheck:", err)
		return archcheck.ExitError
	}
	if d := time.Since(start); *budget > 0 && d > *budget {
		prefix := "archcheck:"
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			prefix = "::warning title=archcheck latency::"
		}
		fmt.Fprintf(stderr, "%s scan took %v, over the %v budget\n", prefix, d.Round(time.Millisecond), *budget)
	}
	if *format == "json" {
		err = rep.WriteJSON(stdout)
	} else {
		err = rep.WriteText(stdout)
	}
	if err != nil {
		return archcheck.ExitError
	}
	return rep.ExitCode()
}

func measure(c *archcheck.Contract, root, cache string, n int, stdout, stderr io.Writer) int {
	var d []time.Duration
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	m0 := ms.Mallocs
	for i := 0; i < n; i++ {
		start := time.Now()
		if _, err := c.Scan(root, archcheck.Options{CachePath: cache}); err != nil {
			fmt.Fprintln(stderr, "archcheck:", err)
			return archcheck.ExitError
		}
		d = append(d, time.Since(start))
	}
	runtime.ReadMemStats(&ms)
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	pct := func(p float64) time.Duration { return d[min(len(d)-1, int(p*float64(len(d))))] }
	mode := "full"
	if cache != "" {
		mode = "incremental"
	}
	fmt.Fprintf(stdout, "archcheck %s scan: n=%d p50=%v p95=%v allocs/scan=%d go=%s %s/%s cpus=%d\n",
		mode, n, pct(0.50), pct(0.95), (ms.Mallocs-m0)/uint64(n), runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
	return archcheck.ExitClean
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.work above the working directory; pass -root")
		}
		dir = parent
	}
}

// checkDoc verifies a document (for example docs/foundation/dependency-policy.md)
// embeds the current layer table between archcontract:layers markers.
func checkDoc(c *archcheck.Contract, path string, stdout, stderr io.Writer) int {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(stderr, "archcheck:", err)
		return archcheck.ExitError
	}
	got, ok := archcheck.SyncBlock(string(data), "layers", c.LayerTable())
	switch {
	case !ok:
		fmt.Fprintf(stdout, "%s: no <!-- archcontract:layers:begin/end --> markers; the document is not synchronized with the contract\n", path)
		return archcheck.ExitViolation
	case got != string(data):
		fmt.Fprintf(stdout, "%s: layer table differs from contract %s; regenerate it from conformance/architecture.json\n", path, c.Version)
		return archcheck.ExitViolation
	}
	fmt.Fprintf(stdout, "%s: in sync with contract %s\n", path, c.Version)
	return archcheck.ExitClean
}
