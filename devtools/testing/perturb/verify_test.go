package perturb

import (
	"errors"
	"reflect"
	"testing"
)

// TestWithoutPerturbationRaceStaysLatent records the baseline: with the same
// GOMAXPROCS pinning but no yield injection, how often the race shows.
func TestWithoutPerturbationRaceStaysLatent(t *testing.T) {
	exposed := 0
	for i := 0; i < 1000; i++ {
		if r := Explore(ExploreConfig{Iterations: 1}, func(*Perturbator) error { return overdraft(nil) }); r.Found {
			exposed++
		}
	}
	t.Logf("without perturbation the race showed in %d/1000 runs", exposed)
}

// TestRaceExposedWithinFiveIterations is the #181 acceptance check: for 1000
// different exploration bases the race is exposed in under 5 iterations, and
// replaying the reported seed reproduces the failure and the decision log.
func TestRaceExposedWithinFiveIterations(t *testing.T) {
	bases := 1000
	if testing.Short() {
		bases = 50
	}
	hist := map[int]int{}
	for base := 1; base <= bases; base++ {
		r := Explore(ExploreConfig{Base: uint64(base), Iterations: 4}, overdraft)
		if !r.Found {
			t.Fatalf("base %d: race not exposed in 4 iterations", base)
		}
		hist[r.Iteration]++
		log, err := Replay(r.Seed, ExploreConfig{}, overdraft)
		if !errors.Is(err, errOverdraft) || !reflect.DeepEqual(log, r.Log) {
			t.Fatalf("base %d: replay of seed %d diverged (err=%v)", base, r.Seed, err)
		}
	}
	t.Logf("iterations to exposure over %d bases: %v", bases, hist)
}

// TestRandomSeedsOnly measures exposure latency without the systematic
// first iteration, so the figure reflects the PRNG schedules alone, and
// replays every exposing seed 10 times.
func TestRandomSeedsOnly(t *testing.T) {
	hist := map[int]int{}
	max, total, replays, diverged := 0, 0, 0, 0
	bases := uint64(1000)
	if testing.Short() {
		bases = 100
	}
	for base := uint64(1); base <= bases; base++ {
		for i := 1; ; i++ {
			seed := SeedFor(base, i)
			log, err := Replay(seed, ExploreConfig{}, overdraft)
			if err == nil {
				if i == 64 {
					t.Fatalf("base %d: not exposed in 64 random iterations", base)
				}
				continue
			}
			hist[i]++
			total += i
			max = maxInt(max, i)
			for r := 0; r < 10; r++ {
				log2, err2 := Replay(seed, ExploreConfig{}, overdraft)
				if !reflect.DeepEqual(log, log2) {
					t.Fatalf("seed %d: decision log diverged", seed)
				}
				replays++
				if err2 == nil {
					diverged++
				}
			}
			break
		}
	}
	under5 := hist[1] + hist[2] + hist[3] + hist[4]
	t.Logf("random-only: mean %.2f, max %d, exposed in <5 iterations for %d/%d bases; outcome replays %d/%d identical",
		float64(total)/float64(bases), max, under5, bases, replays-diverged, replays)
	// Decision logs must match exactly (checked above). Outcomes can diverge
	// when the OS deschedules the single P long enough for sysmon to preempt
	// a goroutine; the 20-round CI probe saw 10/10000 under heavy load
	// (PB-5), so only a systematic loss of reproducibility fails the test.
	if diverged*100 > replays {
		t.Errorf("%d/%d replays did not reproduce the failure (>1%%)", diverged, replays)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
