//go:build unix

package handoff

import (
	"context"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func summarize(ds []time.Duration) string {
	if len(ds) == 0 {
		return "n=0"
	}
	slices.Sort(ds)
	var sum time.Duration
	for _, d := range ds {
		sum += d
	}
	r := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
	return "n=" + strconv.Itoa(len(ds)) + " min=" + r(ds[0]).String() + " p50=" + r(ds[len(ds)/2]).String() +
		" avg=" + r(sum/time.Duration(len(ds))).String() + " max=" + r(ds[len(ds)-1]).String()
}

// TestRunnerReloadUnder10kRequests swaps the child 20 times while 8 keep-alive
// clients send at least 10,000 requests (#174: 100.00% success).
func TestRunnerReloadUnder10kRequests(t *testing.T) {
	if testing.Short() {
		t.Skip("stress")
	}
	addr, l := listener(t)
	r := &Runner{Listeners: []Listener{l}, Grace: 5 * time.Second}
	defer r.Stop()
	var ready, total []time.Duration
	r.OnEvent = func(e Event) {
		if e.Err == nil && e.Generation > 1 {
			ready, total = append(ready, e.ReadyIn), append(total, e.Total)
		}
	}
	ctx := context.Background()
	if err := r.Reload(ctx, helper("app")); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go func() {
		defer close(stop)
		for range 20 {
			time.Sleep(20 * time.Millisecond)
			if err := r.Reload(ctx, helper("app")); err != nil {
				t.Error(err)
			}
		}
	}()
	res := load(addr, 10_000, 8, stop)
	s := r.Stats()
	rate := 100 * float64(res.ok.Load()) / float64(res.ok.Load()+res.failed.Load())
	t.Logf("requests ok=%d failed=%d success=%.2f%% generations=%d reloads=%d reload-failures=%d",
		res.ok.Load(), res.failed.Load(), rate, len(res.pids), s.Reloads, s.Failures)
	t.Logf("successor start→ready: %s", summarize(ready))
	t.Logf("reload start→predecessor drained: %s", summarize(total))
	if res.failed.Load() != 0 || res.ok.Load() < 10_000 || s.Failures != 0 {
		t.Fatalf("handoff dropped requests: failed=%d err=%v", res.failed.Load(), res.lastErr.Load())
	}
}

// TestSelfUpgradeUnder10kRequests re-executes the server on SIGHUP 10 times
// under the same load.
func TestSelfUpgradeUnder10kRequests(t *testing.T) {
	if testing.Short() {
		t.Skip("stress")
	}
	addr, l := listener(t)
	child, err := Start(context.Background(), helper("app"), []Listener{l})
	l.File.Close()
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	pid := child.Cmd.Process.Pid
	var swaps []time.Duration
	go func() {
		defer close(stop)
		for range 10 {
			time.Sleep(20 * time.Millisecond)
			begin := time.Now()
			syscall.Kill(pid, syscall.SIGHUP)
			for time.Since(begin) < 5*time.Second {
				if p, _ := strconv.Atoi(currentPID(addr)); p != 0 && p != pid {
					pid = p
					swaps = append(swaps, time.Since(begin))
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
	}()
	res := load(addr, 10_000, 8, stop)
	syscall.Kill(pid, syscall.SIGTERM)
	t.Logf("requests ok=%d failed=%d generations=%d SIGHUP→first successor response: %s",
		res.ok.Load(), res.failed.Load(), len(res.pids), summarize(swaps))
	if res.failed.Load() != 0 || len(res.pids) != 11 {
		t.Fatalf("failed=%d generations=%d err=%v", res.failed.Load(), len(res.pids), res.lastErr.Load())
	}
}
