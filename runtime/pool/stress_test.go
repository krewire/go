package pool

import (
	"context"
	"crypto/sha256"
	"errors"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krewire/krewire/runtime/supervisor"
)

// settle waits for the goroutine count to return to base (#174 invariant).
func settle(t *testing.T, base int) int {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	n := runtime.NumGoroutine()
	for n > base && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		n = runtime.NumGoroutine()
	}
	return n
}

// TestMillionTasksNoLeak dispatches 1,000,000 tasks from 8 producers through
// a 1024-worker pool for each policy; 1 in 1000 panics, 1 in 997 fails.
func TestMillionTasksNoLeak(t *testing.T) {
	if testing.Short() {
		t.Skip("1M tasks")
	}
	const tasks = 1_000_000
	for _, pol := range []struct {
		name string
		p    Policy
	}{{"block", Block}, {"reject", Reject}, {"shed", Shed}} {
		t.Run(pol.name, func(t *testing.T) {
			base := runtime.NumGoroutine()
			begin := time.Now()
			p := New(Config{Workers: 1024, Queue: 4096, Policy: pol.p})
			var admitted, refused, ran atomic.Int64
			var wg sync.WaitGroup
			for w := range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := w; i < tasks; i += 8 {
						_, err := p.Submit(context.Background(), func(context.Context) error {
							ran.Add(1)
							switch {
							case i%1000 == 0:
								panic("stress")
							case i%997 == 0:
								return errors.New("fail")
							}
							_ = sha256.Sum256([]byte(strconv.Itoa(i)))
							return nil
						})
						if err != nil {
							refused.Add(1)
							continue
						}
						admitted.Add(1)
					}
				}()
			}
			wg.Wait()
			p.Close()
			s := p.Stats()
			after := settle(t, base)
			t.Logf("%s: %s admitted=%d refused=%d ran=%d shed=%d panicked=%d failed=%d goroutines base=%d after=%d",
				pol.name, time.Since(begin).Round(time.Millisecond), admitted.Load(), refused.Load(), ran.Load(), s.Shed, s.Panicked, s.Failed, base, after)
			if admitted.Load()+refused.Load() != tasks || int64(s.Completed)+int64(s.Shed) != admitted.Load() {
				t.Fatalf("accounting: %+v", s)
			}
			if pol.p == Block && (ran.Load() != tasks || s.Panicked != tasks/1000) {
				t.Fatalf("block policy lost tasks: ran=%d %+v", ran.Load(), s)
			}
			if after > base {
				t.Fatalf("leaked %d goroutines", after-base)
			}
		})
	}
}

// TestMillionTaskTreeNoLeak runs 1,000,000 tasks as 1000 supervised
// subtrees of 1000 tasks each (subtrees started from pool workers) and
// checks that every goroutine is gone after Wait. Fail-fast cancellation is
// covered by the supervisor unit tests.
func TestMillionTaskTreeNoLeak(t *testing.T) {
	if testing.Short() {
		t.Skip("1M tasks")
	}
	base := runtime.NumGoroutine()
	begin := time.Now()
	var ran atomic.Int64
	g := supervisor.New(context.Background())
	p := New(Config{Workers: 64, Queue: 64})
	for range 1000 {
		p.Submit(context.Background(), func(context.Context) error {
			return g.Sub(func(c *supervisor.Group) error {
				for range 1000 {
					c.Go(func(ctx context.Context) error {
						ran.Add(1)
						return nil
					})
				}
				return nil
			})
		})
	}
	p.Close()
	err := g.Wait()
	after := settle(t, base)
	t.Logf("tree: %s ran=%d err=%v goroutines base=%d after=%d", time.Since(begin).Round(time.Millisecond), ran.Load(), err, base, after)
	if err != nil || ran.Load() != 1_000_000 || after > base {
		t.Fatalf("err=%v leaked=%d", err, after-base)
	}
}

// BenchmarkPool100k dispatches 100,000 requests (I/O wait + hash) through
// the production pool; compare with internal/feasibility BenchmarkChurn100k.
func BenchmarkPool100k(b *testing.B) {
	for _, workers := range []int{256, 4096} {
		for _, api := range []string{"Submit", "Go"} {
			b.Run("io=5ms/workers="+strconv.Itoa(workers)+"/"+api, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					p := New(Config{Workers: workers, Queue: workers})
					submit := func(fn func(context.Context) error) {
						if api == "Go" {
							p.Go(context.Background(), fn)
						} else {
							p.Submit(context.Background(), fn)
						}
					}
					for i := range 100_000 {
						submit(func(context.Context) error {
							time.Sleep(5 * time.Millisecond)
							_ = sha256.Sum256([]byte(strconv.Itoa(i)))
							return nil
						})
					}
					p.Close()
				}
			})
		}
	}
}
