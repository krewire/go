// Package procbench measures whole-process cost of minimal HTTP services:
// cold start (process spawn to first successful /health response), resident
// set size idle and after a fixed request load, and binary size. It backs
// the process-level numbers in docs/benchmarks/process-baseline.md; run it
// with `go run ./cmd/procbench` from the conformance module.
package procbench

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Sample is one measured process lifetime.
type Sample struct {
	ColdStart time.Duration // cmd.Start to first 200 from /health
	IdleRSS   int64         // bytes, after the first response settles
	LoadRSS   int64         // bytes, after Requests sequential requests
}

// Stats summarizes samples of one metric.
type Stats struct {
	Min, Median, P90, Max float64
}

// Summarize returns min/median/p90/max of values.
func Summarize(values []float64) Stats {
	if len(values) == 0 {
		return Stats{}
	}
	v := append([]float64(nil), values...)
	sort.Float64s(v)
	at := func(q float64) float64 { return v[int(q*float64(len(v)-1)+0.5)] }
	return Stats{Min: v[0], Median: at(0.5), P90: at(0.9), Max: v[len(v)-1]}
}

// Options controls a measurement run.
type Options struct {
	Requests int           // requests sent before LoadRSS (default 1000)
	Settle   time.Duration // wait before IdleRSS (default 200ms)
	Timeout  time.Duration // per-sample start deadline (default 10s)
}

// Measure starts binary once and records a Sample.
func Measure(ctx context.Context, binary string, opt Options) (Sample, error) {
	if opt.Requests == 0 {
		opt.Requests = 1000
	}
	if opt.Settle == 0 {
		opt.Settle = 200 * time.Millisecond
	}
	if opt.Timeout == 0 {
		opt.Timeout = 10 * time.Second
	}
	port, err := freePort()
	if err != nil {
		return Sample{}, err
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/health"
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: false}}
	cmd := exec.CommandContext(ctx, binary)
	cmd.Env = []string{"PORT=" + strconv.Itoa(port), "PATH=/usr/bin:/bin"}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Sample{}, err
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	var s Sample
	deadline := start.Add(opt.Timeout)
	for {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				s.ColdStart = time.Since(start)
				break
			}
		}
		if time.Now().After(deadline) {
			return s, fmt.Errorf("%s: no 200 from /health within %s", binary, opt.Timeout)
		}
		time.Sleep(200 * time.Microsecond)
	}
	time.Sleep(opt.Settle)
	if s.IdleRSS, err = RSS(cmd.Process.Pid); err != nil {
		return s, err
	}
	for i := 0; i < opt.Requests; i++ {
		resp, err := client.Get(url)
		if err != nil {
			return s, err
		}
		resp.Body.Close()
	}
	s.LoadRSS, err = RSS(cmd.Process.Pid)
	return s, err
}

// RSS returns the resident set size of pid in bytes, using ps (Linux and
// macOS report kilobytes for -o rss).
func RSS(pid int) (int64, error) {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, fmt.Errorf("ps rss: %w", err)
	}
	kb, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0, errors.New("ps rss: unexpected output " + strconv.Quote(string(out)))
	}
	return kb * 1024, nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// FileSize returns the size of path in bytes.
func FileSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}
