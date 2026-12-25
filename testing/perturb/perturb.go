// Package perturb injects seeded runtime.Gosched() calls at named yield
// points to shake out latent concurrency bugs, and replays a failing
// schedule from its seed (krewire/krewire#178-#181).
//
// Code under test calls p.Yield("name") (or uses Mutex, Send and Recv) at
// the points where an interleaving matters. A nil *Perturbator is a no-op,
// so instrumented code costs one nil check when perturbation is off.
//
// Determinism: the decision for the n-th visit of a point is a pure function
// of (seed, point, n), independent of how visits to different points
// interleave. With GOMAXPROCS=1 (Run sets it) the Go scheduler is otherwise
// cooperative for short tests, so a seed replays the same schedule. With
// more Ps, true parallelism adds nondeterminism that no seed can capture.
// The rules are specified in docs/foundation/testing-contracts.md.
package perturb

import (
	"hash/fnv"
	"os"
	"runtime"
	"strconv"
	"sync"
)

// EnvSeed names the variable that selects a seed (decimal uint64); it is how
// `krew test --perturb` and a replay command pass a schedule to the tests.
const EnvSeed = "KREW_PERTURB_SEED"

// Defaults.
const (
	DefaultProbability = 0.5
	DefaultMaxYields   = 3
)

// Config configures a Perturbator.
type Config struct {
	Seed uint64
	// Probability that a visit yields; 0 means DefaultProbability. Seed 0
	// is the systematic schedule: every visit yields.
	Probability float64
	// MaxYields bounds consecutive Gosched calls per yielding visit
	// (0: DefaultMaxYields).
	MaxYields int
	// Record keeps the decision log (Log).
	Record bool
}

// goschedPerYield is the number of runtime.Gosched calls per yield unit.
// The scheduler serves the global run queue first on every 61st schedule
// tick, which can hand the CPU straight back to a goroutine that yielded
// once; a second call makes that coincidence negligible, so a replayed seed
// reproduces its outcome and not only its decisions.
const goschedPerYield = 2

// Decision is one recorded yield-point visit.
type Decision struct {
	Point  string `json:"point"`
	Visit  uint64 `json:"visit"`
	Yields int    `json:"yields"`
}

// Perturbator decides, per yield-point visit, whether and how often to call
// runtime.Gosched. It is safe for concurrent use.
type Perturbator struct {
	cfg    Config
	mu     sync.Mutex
	visits map[string]uint64
	log    []Decision
}

// New returns a Perturbator for cfg.
func New(cfg Config) *Perturbator {
	if cfg.Probability <= 0 {
		cfg.Probability = DefaultProbability
	}
	if cfg.MaxYields <= 0 {
		cfg.MaxYields = DefaultMaxYields
	}
	return &Perturbator{cfg: cfg, visits: map[string]uint64{}}
}

// FromEnv returns a Perturbator seeded from KREW_PERTURB_SEED, or nil (no
// perturbation) when the variable is unset or invalid.
func FromEnv() *Perturbator {
	s, ok := os.LookupEnv(EnvSeed)
	if !ok {
		return nil
	}
	seed, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil
	}
	return New(Config{Seed: seed})
}

// Seed returns the seed, for logging a replay command.
func (p *Perturbator) Seed() uint64 {
	if p == nil {
		return 0
	}
	return p.cfg.Seed
}

// Yield is a yield point. It may call runtime.Gosched up to MaxYields times.
func (p *Perturbator) Yield(point string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	visit := p.visits[point]
	p.visits[point] = visit + 1
	n := p.decide(point, visit)
	if p.cfg.Record {
		p.log = append(p.log, Decision{Point: point, Visit: visit, Yields: n})
	}
	p.mu.Unlock()
	for i := 0; i < n*goschedPerYield; i++ {
		runtime.Gosched()
	}
}

// decide is a pure function of (seed, point, visit).
func (p *Perturbator) decide(point string, visit uint64) int {
	h := fnv.New64a()
	h.Write([]byte(point))
	x := mix(p.cfg.Seed ^ h.Sum64() ^ mix(visit+1))
	if p.cfg.Seed != 0 && float64(x>>11)/(1<<53) >= p.cfg.Probability {
		return 0
	}
	return 1 + int(mix(x)%uint64(p.cfg.MaxYields))
}

// mix is the SplitMix64 finaliser.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// Log returns a copy of the recorded decisions (Config.Record).
func (p *Perturbator) Log() []Decision {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Decision(nil), p.log...)
}

// Visits returns the total number of yield-point visits.
func (p *Perturbator) Visits() uint64 {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var n uint64
	for _, v := range p.visits {
		n += v
	}
	return n
}

// Mutex is a sync.Mutex with yield points before Lock and after Unlock.
type Mutex struct {
	P    *Perturbator
	Name string
	mu   sync.Mutex
}

func (m *Mutex) Lock() {
	m.P.Yield(m.Name + ":lock")
	m.mu.Lock()
}

func (m *Mutex) Unlock() {
	m.mu.Unlock()
	m.P.Yield(m.Name + ":unlock")
}

// Send yields, then sends v on ch.
func Send[T any](p *Perturbator, point string, ch chan<- T, v T) {
	p.Yield(point)
	ch <- v
}

// Recv yields, then receives from ch.
func Recv[T any](p *Perturbator, point string, ch <-chan T) (T, bool) {
	p.Yield(point)
	v, ok := <-ch
	return v, ok
}
