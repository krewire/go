package event

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

type userRegistered struct {
	UserID int
	Email  string
}

type orderPaid struct {
	OrderID string
}

func TestBusSyncAndAsyncDispatch(t *testing.T) {
	bus := NewBus()

	var syncCount atomic.Int32
	var asyncCount atomic.Int32

	Listen(bus, func(ctx context.Context, ev userRegistered) error {
		syncCount.Add(1)
		if ev.UserID != 7 {
			return errors.New("unexpected user id")
		}
		return nil
	})
	ListenAsync(bus, func(ctx context.Context, ev userRegistered) error {
		asyncCount.Add(1)
		return nil
	})

	if err := Dispatch(context.Background(), bus, userRegistered{UserID: 7, Email: "a@b.c"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := bus.Wait(context.Background()); err != nil {
		t.Fatalf("Wait: %v", err)
	}

	if syncCount.Load() != 1 || asyncCount.Load() != 1 {
		t.Fatalf("counts = (%d, %d), want (1, 1)", syncCount.Load(), asyncCount.Load())
	}
}

func TestBusFakeAndSpy(t *testing.T) {
	bus := NewBus()
	var called bool
	Listen(bus, func(ctx context.Context, ev orderPaid) error {
		called = true
		return nil
	})

	rec := bus.Fake()
	if err := Dispatch(context.Background(), bus, orderPaid{OrderID: "ord-1"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if called {
		t.Fatal("listener should not run in Fake mode")
	}
	if !HasDispatched[orderPaid](rec) {
		t.Fatal("expected orderPaid to be recorded")
	}
	if HasDispatched[userRegistered](rec) {
		t.Fatal("did not expect userRegistered to be recorded")
	}

	rec.Reset()
	if len(rec.Events()) != 0 {
		t.Fatal("expected recorder to be empty after Reset")
	}
}
