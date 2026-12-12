package perturb

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
)

// SeedFor returns the seed of exploration iteration i from base. Iteration 0
// is always the systematic schedule (seed 0, yield at every visit), which
// exposes single-preemption atomicity violations on the first try.
func SeedFor(base uint64, i int) uint64 {
	if i == 0 {
		return 0
	}
	s := mix(base + uint64(i))
	if s == 0 {
		s = 1
	}
	return s
}

// ExploreConfig configures Explore.
type ExploreConfig struct {
	Base        uint64
	Iterations  int
	Probability float64
	MaxYields   int
	// Parallel keeps the current GOMAXPROCS instead of pinning it to 1.
	// Replays are then best-effort.
	Parallel bool
}

// Result reports the first failing schedule found by Explore.
type Result struct {
	Found     bool
	Seed      uint64
	Iteration int // 1-based count of iterations executed
	Err       error
	Log       []Decision
}

// Explore runs fn under successive seeds until it returns an error or the
// iterations are exhausted.
func Explore(cfg ExploreConfig, fn func(p *Perturbator) error) Result {
	if !cfg.Parallel {
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	}
	for i := 0; i < cfg.Iterations; i++ {
		seed := SeedFor(cfg.Base, i)
		p := New(Config{Seed: seed, Probability: cfg.Probability, MaxYields: cfg.MaxYields, Record: true})
		if err := fn(p); err != nil {
			return Result{Found: true, Seed: seed, Iteration: i + 1, Err: err, Log: p.Log()}
		}
	}
	return Result{Iteration: cfg.Iterations}
}

// Replay runs fn once under seed with the same pinning as Explore.
func Replay(seed uint64, cfg ExploreConfig, fn func(p *Perturbator) error) ([]Decision, error) {
	if !cfg.Parallel {
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	}
	p := New(Config{Seed: seed, Probability: cfg.Probability, MaxYields: cfg.MaxYields, Record: true})
	err := fn(p)
	return p.Log(), err
}

// Run is the testing entry point: it runs fn as one subtest per seed and
// names the seed, so a failure prints its own replay command. When
// KREW_PERTURB_SEED is set, only that seed runs.
func Run(t *testing.T, iterations int, fn func(t *testing.T, p *Perturbator)) {
	t.Helper()
	parent := t.Name()
	seeds := make([]uint64, 0, iterations)
	if s, ok := os.LookupEnv(EnvSeed); ok {
		seed, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatalf("perturb: invalid %s=%q", EnvSeed, s)
		}
		seeds = append(seeds, seed)
	} else {
		for i := 0; i < iterations; i++ {
			seeds = append(seeds, SeedFor(1, i))
		}
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			p := New(Config{Seed: seed})
			fn(t, p)
			if t.Failed() {
				t.Logf("replay: %s=%d go test -run '^%s$'", EnvSeed, seed, parent)
			}
		})
	}
}
