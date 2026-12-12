package pool

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/krewire/krewire/runtime/supervisor"
)

func TestRunsAndRecoversPanics(t *testing.T) {
	p := New(Config{Workers: 2, Queue: 4})
	defer p.Close()
	bad, _ := p.Submit(context.Background(), func(context.Context) error { panic("x") })
	exit, _ := p.Submit(context.Background(), func(context.Context) error { runtime.Goexit(); return nil })
	good, _ := p.Submit(context.Background(), func(context.Context) error { return nil })
	var pe *supervisor.PanicError
	if err := bad.Wait(context.Background()); !errors.As(err, &pe) {
		t.Fatalf("panic task = %v", err)
	}
	if err := exit.Wait(context.Background()); !errors.Is(err, supervisor.ErrGoexit) {
		t.Fatalf("goexit task = %v", err)
	}
	if err := good.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 10 { // workers survived: capacity is intact
		tk, err := p.Submit(context.Background(), func(context.Context) error { return nil })
		if err != nil || tk.Wait(context.Background()) != nil {
			t.Fatal("pool lost workers")
		}
	}
	if s := p.Stats(); s.Panicked != 2 || s.Completed != 13 {
		t.Fatalf("stats = %+v", s)
	}
}

// saturate occupies every worker until release is closed.
func saturate(t *testing.T, p *Pool, n int) chan struct{} {
	release := make(chan struct{})
	started := make(chan struct{}, n)
	for range n {
		if _, err := p.Submit(context.Background(), func(context.Context) error { started <- struct{}{}; <-release; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for range n {
		<-started
	}
	return release
}

func TestRejectPolicy(t *testing.T) {
	p := New(Config{Workers: 1, Queue: 1, Policy: Reject})
	release := saturate(t, p, 1)
	if _, err := p.Submit(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Submit(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, ErrFull) {
		t.Fatalf("err = %v", err)
	}
	if s := p.Stats(); !s.Saturated() || s.Rejected != 1 {
		t.Fatalf("saturated pool not reported: %+v", s)
	}
	close(release)
	p.Close()
}

func TestShedPolicyDropsOldest(t *testing.T) {
	p := New(Config{Workers: 1, Queue: 2, Policy: Shed})
	release := saturate(t, p, 1)
	var tasks []*Task
	for range 4 {
		tk, err := p.Submit(context.Background(), func(context.Context) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, tk)
	}
	close(release)
	p.Close()
	for i, tk := range tasks {
		want := error(nil)
		if i < 2 {
			want = ErrShed
		}
		if err := tk.Err(); !errors.Is(err, want) {
			t.Fatalf("task %d = %v, want %v", i, err, want)
		}
	}
}

func TestBlockPolicyHonoursContextAndClose(t *testing.T) {
	p := New(Config{Workers: 1, Queue: 0})
	release := saturate(t, p, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.Submit(ctx, func(context.Context) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	blocked := make(chan error, 1)
	go func() {
		_, err := p.Submit(context.Background(), func(context.Context) error { return nil })
		blocked <- err
	}()
	time.Sleep(10 * time.Millisecond)
	go func() { time.Sleep(10 * time.Millisecond); close(release) }()
	p.Close()
	if err := <-blocked; err != nil && !errors.Is(err, ErrClosed) {
		t.Fatalf("blocked submit = %v", err)
	}
	if _, err := p.Submit(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Fatalf("after close = %v", err)
	}
}

func TestCancelledTaskIsSkipped(t *testing.T) {
	p := New(Config{Workers: 1, Queue: 1})
	release := saturate(t, p, 1)
	ctx, cancel := context.WithCancel(context.Background())
	tk, _ := p.Submit(ctx, func(context.Context) error { t.Error("ran"); return nil })
	cancel()
	close(release)
	if err := tk.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	p.Close()
}
