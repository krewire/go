package synctime

import (
	"context"
	"errors"
	"testing"
	"time"
)

var errTimeout = errors.New("timeout")

// awaitResult is representative production code: it waits for a result or
// gives up after timeout, reading time only through the injected Clock.
func awaitResult(clk Clock, results <-chan int, timeout time.Duration) (int, error) {
	t := clk.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-results:
		return r, nil
	case <-t.C():
		return 0, errTimeout
	}
}

// retryWithBackoff sleeps between attempts through the Clock.
func retryWithBackoff(clk Clock, attempts int, base time.Duration, op func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = op(); err == nil {
			return nil
		}
		clk.Sleep(base << i)
	}
	return err
}

// TestSyntheticTimeoutSuite is the #177 feasibility suite: twenty cases that
// each wait on a 10-second timeout (200 virtual seconds in total) plus an
// exponential-backoff case. With the Virtual clock it needs no wall-clock
// sleep. The wall time is logged; the assertion is deliberately loose so the
// test itself can never become timing-flaky.
func TestSyntheticTimeoutSuite(t *testing.T) {
	start := time.Now()
	for i := 0; i < 20; i++ {
		v := NewVirtual()
		results := make(chan int)
		errc := make(chan error, 1)
		go func() {
			_, err := awaitResult(v, results, 10*time.Second)
			errc <- err
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := v.WaitPending(ctx, 1); err != nil {
			cancel()
			t.Fatal(err)
		}
		cancel()
		v.Advance(10 * time.Second)
		if err := <-errc; !errors.Is(err, errTimeout) {
			t.Fatalf("case %d: err = %v", i, err)
		}
		if v.Since(Epoch) != 10*time.Second {
			t.Fatalf("case %d: virtual elapsed %v", i, v.Since(Epoch))
		}
	}
	auto := NewVirtual(WithAutoStep())
	calls := 0
	err := retryWithBackoff(auto, 5, time.Second, func() error { calls++; return errTimeout })
	if !errors.Is(err, errTimeout) || calls != 5 || auto.Since(Epoch) != 31*time.Second {
		t.Fatalf("backoff: err=%v calls=%d elapsed=%v", err, calls, auto.Since(Epoch))
	}
	wall := time.Since(start)
	t.Logf("virtual time simulated: 231s; wall time: %v", wall)
	if wall > 5*time.Second {
		t.Fatalf("suite took %v of wall time; the virtual clock is sleeping", wall)
	}
}

func BenchmarkTimeoutCase(b *testing.B) {
	for b.Loop() {
		v := NewVirtual()
		results := make(chan int)
		errc := make(chan error, 1)
		go func() {
			_, err := awaitResult(v, results, 10*time.Second)
			errc <- err
		}()
		_ = v.WaitPending(context.Background(), 1)
		v.Advance(10 * time.Second)
		<-errc
	}
}

func BenchmarkTimerScheduleDispatch(b *testing.B) {
	v := NewVirtual()
	for b.Loop() {
		v.AfterFunc(time.Second, func() {})
		v.Advance(time.Second)
	}
}
