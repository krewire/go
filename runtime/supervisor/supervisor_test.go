package supervisor

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestFirstFailureCancelsSiblings(t *testing.T) {
	g := New(context.Background())
	boom := errors.New("boom")
	var cancelled atomic.Int32
	for range 5 {
		g.Go(func(ctx context.Context) error {
			<-ctx.Done()
			cancelled.Add(1)
			return ctx.Err()
		})
	}
	g.Go(func(context.Context) error { return boom })
	if err := g.Wait(); !errors.Is(err, boom) || errors.Is(err, context.Canceled) {
		t.Fatalf("Wait = %v, want only boom", err)
	}
	if cancelled.Load() != 5 {
		t.Fatalf("cancelled = %d", cancelled.Load())
	}
}

func TestParentCancellationTerminatesTree(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	g := New(ctx)
	var leaves atomic.Int32
	g.Sub(func(c *Group) error {
		for range 3 {
			c.Sub(func(cc *Group) error {
				cc.Go(func(ctx context.Context) error { <-ctx.Done(); leaves.Add(1); return nil })
				return nil
			})
		}
		return nil
	})
	time.AfterFunc(10*time.Millisecond, cancel)
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	if leaves.Load() != 3 {
		t.Fatalf("leaves = %d", leaves.Load())
	}
	if err := g.Go(func(context.Context) error { return nil }); err == nil {
		t.Fatal("Go on a finished group started a task")
	}
}

func TestPanicBoundary(t *testing.T) {
	g := New(context.Background())
	g.Go(func(context.Context) error { panic("kaboom") })
	err := g.Wait()
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != "kaboom" || len(pe.Stack) == 0 {
		t.Fatalf("err = %v", err)
	}
	sentinel := errors.New("wrapped")
	if err := Protect(func() error { panic(sentinel) }); !errors.Is(err, sentinel) {
		t.Fatalf("Protect = %v", err)
	}
}

func TestGoexitReported(t *testing.T) {
	g := New(context.Background())
	g.Go(func(context.Context) error { runtime.Goexit(); return nil })
	if err := g.Wait(); !errors.Is(err, ErrGoexit) {
		t.Fatalf("err = %v", err)
	}
}

func TestSubPanicCancelsChildren(t *testing.T) {
	g := New(context.Background())
	done := make(chan struct{})
	g.Sub(func(c *Group) error {
		c.Go(func(ctx context.Context) error { <-ctx.Done(); close(done); return nil })
		panic("sub")
	})
	err := g.Wait()
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v", err)
	}
	select {
	case <-done:
	default:
		t.Fatal("child task outlived its parent")
	}
}
