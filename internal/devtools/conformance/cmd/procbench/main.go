// Command procbench builds the procbench reference targets with
// CGO_ENABLED=0 and records process-level cold start and RSS samples.
//
//	cd conformance && go run ./cmd/procbench -n 20 -out ../benchmarks/process-<date>-<host>.json
//
// The JSON artifact records commit, OS, CPU, Go version, build flags,
// sample count, request load, and per-target statistics. See
// docs/benchmarks/process-baseline.md for the method and published results.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"pkg.krewire.com/go/internal/devtools/conformance/procbench"
)

type metric struct {
	Unit string `json:"unit"`
	procbench.Stats
}

type target struct {
	Name        string            `json:"name"`
	Package     string            `json:"package"`
	BinaryBytes int64             `json:"binary_bytes"`
	Metrics     map[string]metric `json:"metrics"`
}

type result struct {
	Schema      string            `json:"schema"`
	Commit      string            `json:"commit"`
	Date        string            `json:"date"`
	Environment map[string]string `json:"environment"`
	BuildFlags  string            `json:"build_flags"`
	Samples     int               `json:"samples"`
	Requests    int               `json:"requests_before_load_rss"`
	Method      string            `json:"method"`
	Targets     []target          `json:"targets"`
}

func main() {
	n := flag.Int("n", 20, "samples (process launches) per target")
	reqs := flag.Int("requests", 1000, "sequential requests before the load RSS reading")
	out := flag.String("out", "", "write the JSON artifact to this path")
	flag.Parse()
	if err := run(*n, *reqs, *out); err != nil {
		fmt.Fprintln(os.Stderr, "procbench:", err)
		os.Exit(1)
	}
}

func cmdOut(name string, args ...string) string {
	b, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func cpuModel() string {
	if m := cmdOut("sysctl", "-n", "machdep.cpu.brand_string"); m != "" {
		return m
	}
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "model name") {
				_, v, _ := strings.Cut(l, ":")
				return strings.TrimSpace(v)
			}
		}
	}
	return "unknown"
}

func run(n, reqs int, out string) error {
	tmp, err := os.MkdirTemp("", "procbench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	const flags = "CGO_ENABLED=0 go build -trimpath"
	res := result{
		Schema:  "krewire.process-benchmark/v1",
		Commit:  cmdOut("git", "rev-parse", "HEAD"),
		Date:    time.Now().UTC().Format(time.RFC3339),
		Samples: n, Requests: reqs, BuildFlags: flags,
		Environment: map[string]string{
			"goos": runtime.GOOS, "goarch": runtime.GOARCH, "go": cmdOut("go", "env", "GOVERSION"),
			"cpu": cpuModel(), "cpus": fmt.Sprint(runtime.NumCPU()), "os": cmdOut("uname", "-srm"),
		},
		Method: "Each sample launches a fresh process on a free loopback port. cold_start: time from exec to the " +
			"first HTTP 200 from GET /health (includes process spawn, Go runtime init, listen; client polls every " +
			"200µs over loopback). idle_rss: ps -o rss 200ms after the first response. load_rss: ps -o rss after N " +
			"sequential keep-alive GET /health requests. Statistics are over all samples.",
	}
	if dirty := cmdOut("git", "status", "--porcelain"); dirty != "" {
		res.Commit += "+dirty"
	}
	for _, name := range []string{"stdlib", "router", "web"} {
		pkg := "./procbench/targets/" + name
		bin := filepath.Join(tmp, name)
		build := exec.Command("go", "build", "-trimpath", "-o", bin, pkg)
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := build.CombinedOutput(); err != nil {
			return fmt.Errorf("build %s: %v\n%s", name, err, b)
		}
		size, err := procbench.FileSize(bin)
		if err != nil {
			return err
		}
		var cold, idle, load []float64
		for i := 0; i < n; i++ {
			s, err := procbench.Measure(context.Background(), bin, procbench.Options{Requests: reqs})
			if err != nil {
				return err
			}
			cold = append(cold, float64(s.ColdStart.Microseconds())/1000)
			idle = append(idle, float64(s.IdleRSS)/(1<<20))
			load = append(load, float64(s.LoadRSS)/(1<<20))
		}
		t := target{Name: name, Package: "pkg.krewire.com/go/internal/devtools/conformance/procbench/targets/" + name, BinaryBytes: size,
			Metrics: map[string]metric{
				"cold_start": {"ms", procbench.Summarize(cold)},
				"idle_rss":   {"MiB", procbench.Summarize(idle)},
				"load_rss":   {"MiB", procbench.Summarize(load)},
			}}
		res.Targets = append(res.Targets, t)
		fmt.Printf("%-7s bin %5.1f MiB | cold start median %6.2f ms p90 %6.2f | idle RSS median %5.1f MiB max %5.1f | load RSS median %5.1f MiB max %5.1f\n",
			name, float64(size)/(1<<20), t.Metrics["cold_start"].Median, t.Metrics["cold_start"].P90,
			t.Metrics["idle_rss"].Median, t.Metrics["idle_rss"].Max, t.Metrics["load_rss"].Median, t.Metrics["load_rss"].Max)
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	if out == "" {
		_, err = os.Stdout.Write(append(data, '\n'))
		return err
	}
	return os.WriteFile(out, append(data, '\n'), 0o644)
}
