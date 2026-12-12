package perturb

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
)

// account has a latent check-then-act bug: every access is atomic, so the
// race detector stays silent, but the balance check and the store are not
// one atomic step.
type account struct{ bal atomic.Int64 }

func (a *account) withdraw(p *Perturbator, amt int64) bool {
	b := a.bal.Load()
	p.Yield("withdraw:after-load")
	if b < amt {
		return false
	}
	a.bal.Store(b - amt)
	return true
}

var errOverdraft = errors.New("both withdrawals succeeded")

// overdraft runs two concurrent withdrawals of 70 from 100; only one may
// succeed.
func overdraft(p *Perturbator) error {
	a := &account{}
	a.bal.Store(100)
	var ok atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a.withdraw(p, 70) {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() == 2 {
		return errOverdraft
	}
	return nil
}

func TestDecisionIsPureFunctionOfSeedPointVisit(t *testing.T) {
	a, b := New(Config{Seed: 42}), New(Config{Seed: 42})
	for i := uint64(0); i < 200; i++ {
		for _, pt := range []string{"x", "y", "z"} {
			if a.decide(pt, i) != b.decide(pt, i) {
				t.Fatalf("decision differs at %s/%d", pt, i)
			}
		}
	}
	always := New(Config{Seed: 0})
	for i := uint64(0); i < 100; i++ {
		if always.decide("x", i) == 0 {
			t.Fatal("seed 0 must yield at every visit")
		}
	}
	var nilP *Perturbator
	nilP.Yield("noop")
	if nilP.Seed() != 0 || nilP.Log() != nil || nilP.Visits() != 0 {
		t.Fatal("nil Perturbator must be a no-op")
	}
}

func TestPrimitivesAndRun(t *testing.T) {
	p := New(Config{Seed: 7, Record: true})
	m := &Mutex{P: p, Name: "m"}
	ch := make(chan int, 1)
	m.Lock()
	Send(p, "send", ch, 1)
	m.Unlock()
	if v, ok := Recv(p, "recv", ch); v != 1 || !ok {
		t.Fatal("Recv")
	}
	if p.Visits() != 4 || len(p.Log()) != 4 {
		t.Fatalf("visits=%d log=%d", p.Visits(), len(p.Log()))
	}
	var seen []string
	Run(t, 3, func(t *testing.T, p *Perturbator) { seen = append(seen, fmt.Sprint(p.Seed())) })
	if len(seen) != 3 || seen[0] != "0" {
		t.Fatalf("seeds = %v", seen)
	}
	t.Setenv(EnvSeed, "99")
	if FromEnv().Seed() != 99 {
		t.Fatal("FromEnv")
	}
	seen = nil
	Run(t, 3, func(t *testing.T, p *Perturbator) { seen = append(seen, fmt.Sprint(p.Seed())) })
	if fmt.Sprint(seen) != "[99]" {
		t.Fatalf("env replay ran %v", seen)
	}
	os.Unsetenv(EnvSeed)
	if FromEnv() != nil {
		t.Fatal("FromEnv without variable must be nil")
	}
}
