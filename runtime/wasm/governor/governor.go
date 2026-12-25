// Package governor monitors heap usage and returns memory to the OS under
// pressure (contracts GOV-* in docs/foundation/runtime-contracts.md).
//
// The governor samples runtime/metrics, which does not stop the world. When
// the live heap exceeds SoftLimit it calls debug.FreeOSMemory at most once
// per Cooldown; when HardLimit is set it installs it with
// debug.SetMemoryLimit for the lifetime of Run.
package governor

import (
	"context"
	"math"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"time"
)

// Defaults sized for the 10-30 MB S2 envelope (architecture.md §3).
const (
	DefaultSoftLimit = 16 << 20
	DefaultInterval  = 250 * time.Millisecond
	DefaultCooldown  = 2 * time.Second
)

// Config tunes a Governor. Zero values take the defaults; HardLimit 0 leaves
// the runtime memory limit untouched.
type Config struct {
	SoftLimit  uint64
	HardLimit  uint64
	Interval   time.Duration
	Cooldown   time.Duration
	OnPressure func(Sample)
}

// Sample is one reading of the runtime memory metrics.
type Sample struct {
	HeapLive   uint64 // bytes in live and not-yet-swept heap objects
	Total      uint64 // all memory mapped by the Go runtime
	Released   uint64 // heap memory returned to the OS
	Goroutines uint64
}

var metricNames = []string{
	"/memory/classes/heap/objects:bytes",
	"/memory/classes/total:bytes",
	"/memory/classes/heap/released:bytes",
	"/sched/goroutines:goroutines",
}

// Governor is a heap monitor. Use New.
type Governor struct {
	cfg      Config
	mu       sync.Mutex
	samples  []metrics.Sample
	lastFree time.Time
	pressure atomic.Bool
	frees    atomic.Uint64
}

// New returns a governor; call Run to start monitoring or Check to sample
// on demand.
func New(cfg Config) *Governor {
	if cfg.SoftLimit == 0 {
		cfg.SoftLimit = DefaultSoftLimit
	}
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	if cfg.Cooldown <= 0 {
		cfg.Cooldown = DefaultCooldown
	}
	g := &Governor{cfg: cfg, samples: make([]metrics.Sample, len(metricNames))}
	for i, n := range metricNames {
		g.samples[i].Name = n
	}
	return g
}

// Read returns the current memory sample.
func (g *Governor) Read() Sample {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.read()
}

func (g *Governor) read() Sample {
	metrics.Read(g.samples)
	return Sample{
		HeapLive: g.samples[0].Value.Uint64(), Total: g.samples[1].Value.Uint64(),
		Released: g.samples[2].Value.Uint64(), Goroutines: g.samples[3].Value.Uint64(),
	}
}

// Check samples once and enforces SoftLimit. It reports whether
// debug.FreeOSMemory was invoked.
func (g *Governor) Check() (Sample, bool) {
	g.mu.Lock()
	s := g.read()
	over := s.HeapLive > g.cfg.SoftLimit
	g.pressure.Store(over)
	free := over && time.Since(g.lastFree) >= g.cfg.Cooldown
	if free {
		g.lastFree = time.Now()
	}
	g.mu.Unlock()
	if !free {
		return s, false
	}
	debug.FreeOSMemory()
	g.frees.Add(1)
	if g.cfg.OnPressure != nil {
		g.cfg.OnPressure(s)
	}
	return s, true
}

// UnderPressure reports whether the last sample exceeded SoftLimit (GOV-4).
func (g *Governor) UnderPressure() bool { return g.pressure.Load() }

// Frees returns how many times FreeOSMemory has been invoked.
func (g *Governor) Frees() uint64 { return g.frees.Load() }

// Run samples every Interval until ctx is done. With HardLimit set, the
// previous runtime memory limit is restored on return (GOV-3).
func (g *Governor) Run(ctx context.Context) {
	if g.cfg.HardLimit > 0 {
		limit := int64(math.MaxInt64)
		if g.cfg.HardLimit < math.MaxInt64 {
			limit = int64(g.cfg.HardLimit)
		}
		prev := debug.SetMemoryLimit(limit)
		defer debug.SetMemoryLimit(prev)
	}
	t := time.NewTicker(g.cfg.Interval)
	defer t.Stop()
	for {
		g.Check()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
