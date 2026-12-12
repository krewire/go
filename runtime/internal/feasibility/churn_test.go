package feasibility

import (
	"crypto/sha256"
	"runtime"
	"runtime/metrics"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// requests is the simulated request volume per benchmark operation (#170).
const requests = 100_000

// handle simulates one request: an I/O wait (a downstream call) followed by
// hashing work.
func handle(i int, ioWait time.Duration) {
	time.Sleep(ioWait)
	var buf [64]byte
	copy(buf[:], strconv.Itoa(i))
	_ = sha256.Sum256(buf[:])
}

// peakSampler records the peak goroutine count and live heap while a
// benchmark operation runs.
type peakSampler struct {
	stop       chan struct{}
	done       chan struct{}
	goroutines atomic.Int64
	heap       atomic.Uint64
}

func startSampler() *peakSampler {
	s := &peakSampler{stop: make(chan struct{}), done: make(chan struct{})}
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/stacks:bytes"}}
	go func() {
		defer close(s.done)
		t := time.NewTicker(500 * time.Microsecond)
		defer t.Stop()
		for {
			if g := int64(runtime.NumGoroutine()); g > s.goroutines.Load() {
				s.goroutines.Store(g)
			}
			metrics.Read(sample)
			if h := sample[0].Value.Uint64() + sample[1].Value.Uint64(); h > s.heap.Load() {
				s.heap.Store(h)
			}
			select {
			case <-s.stop:
				return
			case <-t.C:
			}
		}
	}()
	return s
}

func (s *peakSampler) report(b *testing.B) {
	close(s.stop)
	<-s.done
	b.ReportMetric(float64(s.goroutines.Load()), "peak-goroutines")
	b.ReportMetric(float64(s.heap.Load())/(1<<20), "peak-heap+stack-MiB")
}

// unbounded is the goroutine-per-request pattern Phase 1 replaces.
func unbounded(wait time.Duration) {
	var wg sync.WaitGroup
	wg.Add(requests)
	for i := 0; i < requests; i++ {
		go func() { defer wg.Done(); handle(i, wait) }()
	}
	wg.Wait()
}

// boundedPrototype is the minimal fixed-worker prototype: n goroutines drain
// a bounded channel, so the goroutine count never exceeds n+1.
func boundedPrototype(n int, wait time.Duration) {
	jobs := make(chan int, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for w := 0; w < n; w++ {
		go func() {
			defer wg.Done()
			for i := range jobs {
				handle(i, wait)
			}
		}()
	}
	for i := 0; i < requests; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}

func BenchmarkChurn100k(b *testing.B) {
	run := func(name string, fn func()) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			runtime.GC()
			s := startSampler()
			for b.Loop() {
				fn()
			}
			s.report(b)
		})
	}
	for _, wait := range []time.Duration{100 * time.Microsecond, 5 * time.Millisecond} {
		io := "io=" + wait.String()
		run(io+"/unbounded", func() { unbounded(wait) })
		for _, n := range []int{runtime.GOMAXPROCS(0) * 32, 1024, 4096} {
			run(io+"/bounded-"+strconv.Itoa(n), func() { boundedPrototype(n, wait) })
		}
	}
}
