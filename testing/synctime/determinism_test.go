package synctime

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"
)

// simulate runs a multi-timer workload: 60 one-shot callbacks with seeded
// random deadlines that re-arm, reset and stop each other, three tickers,
// and channel timers drained by the driver. It returns the full event trace.
func simulate() (string, int) {
	v := NewVirtual()
	rng := rand.New(rand.NewPCG(2027, 1))
	var b strings.Builder
	rec := func(format string, args ...any) {
		fmt.Fprintf(&b, "%v ", v.Since(Epoch))
		fmt.Fprintf(&b, format, args...)
		b.WriteByte('\n')
	}
	timers := make([]Timer, 60)
	rearmed := make([]bool, len(timers))
	for i := range timers {
		i := i
		d := time.Duration(1+rng.IntN(10_000)) * time.Millisecond
		action := rng.IntN(4)
		target := rng.IntN(len(timers))
		delay := time.Duration(1+rng.IntN(500)) * time.Millisecond
		timers[i] = v.AfterFunc(d, func() {
			rec("cb%d action=%d target=%d", i, action, target)
			switch action {
			case 0: // re-arm itself once more
				if !rearmed[i] {
					rearmed[i] = true
					rec("rearm%d", i)
					timers[i].Reset(delay)
				}
			case 1:
				rec("stop%d=%v", target, timers[target].Stop())
			case 2:
				rec("reset%d=%v", target, timers[target].Reset(delay))
			case 3:
				v.AfterFunc(delay, func() { rec("child-of-%d", i) })
			}
		})
	}
	tickers := []Ticker{v.NewTicker(7 * time.Millisecond), v.NewTicker(13 * time.Millisecond), v.NewTicker(time.Second)}
	chTimers := []Timer{v.NewTimer(1500 * time.Millisecond), v.NewTimer(4 * time.Second)}
	steps := 0
	for v.Since(Epoch) < 12*time.Second && v.Step() {
		steps++
		for k, tk := range tickers {
			select {
			case at := <-tk.C():
				rec("tick%d@%v", k, at.Sub(Epoch))
			default:
			}
		}
		for k, tm := range chTimers {
			select {
			case at := <-tm.C():
				rec("timer%d@%v", k, at.Sub(Epoch))
				tm.Reset(time.Duration(k+1) * 900 * time.Millisecond)
			default:
			}
		}
		if steps == 500 {
			tickers[1].Reset(3 * time.Millisecond)
			tickers[0].Stop()
		}
	}
	return b.String(), steps
}

// TestMultiTimerDeterminism is the #181 acceptance check: 1000 runs of the
// simulation produce byte-identical traces.
func TestMultiTimerDeterminism(t *testing.T) {
	iterations := 1000
	if testing.Short() || raceEnabled {
		iterations = 50
	}
	first, steps := simulate()
	want := sha256.Sum256([]byte(first))
	lines := strings.Count(first, "\n")
	start := time.Now()
	for i := 1; i < iterations; i++ {
		got, _ := simulate()
		if sha256.Sum256([]byte(got)) != want {
			t.Fatalf("iteration %d diverged", i)
		}
	}
	t.Logf("%d iterations identical: %d steps, %d trace lines, sha256 %x, %v per iteration",
		iterations, steps, lines, want[:8], time.Since(start)/time.Duration(iterations))
	if lines < 1000 {
		t.Fatalf("simulation too small to be meaningful: %d events", lines)
	}
}

// TestConcurrentUseIsRaceFree hammers one clock from several goroutines while
// another advances it; run with -race. Ordering is not asserted (VT-3 covers
// a single driver), only monotonic time and the absence of races.
func TestConcurrentUseIsRaceFree(t *testing.T) {
	v := NewVirtual()
	var wg sync.WaitGroup
	var mu sync.Mutex
	last := Epoch
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 3000; i++ {
				tm := v.AfterFunc(time.Duration(1+(g*7+i)%50)*time.Millisecond, func() {
					mu.Lock()
					defer mu.Unlock()
					if now := v.Now(); now.Before(last) {
						t.Errorf("time went backwards: %v < %v", now, last)
					} else {
						last = now
					}
				})
				if i%3 == 0 {
					tm.Stop()
				}
				if i%5 == 0 {
					tm.Reset(time.Millisecond)
				}
				_ = v.Pending()
			}
		}(g)
	}
	for i := 0; i < 2000; i++ {
		v.Advance(time.Millisecond)
	}
	wg.Wait()
	v.Advance(time.Second)
	if v.Pending() != 0 {
		t.Fatalf("%d events left after draining", v.Pending())
	}
}
