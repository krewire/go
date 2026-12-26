package event_test

import (
	"context"
	"sync/atomic"
	"testing"

	"pkg.krewire.com/go/messaging/event"
)

type orderPlaced struct {
	event.BaseEvent
	OrderID string
}

func TestEventBusAndDispatcherContracts(t *testing.T) {
	bus := event.NewBus()
	var dispatcher event.EventDispatcher = bus
	var ifaceBus event.EventBus = bus

	var syncSeen string
	var asyncCount atomic.Int32

	ifaceBus.Subscribe("order.placed", func(_ context.Context, ev event.Event) error {
		if op, ok := ev.(orderPlaced); ok {
			syncSeen = op.OrderID
		}
		return nil
	})
	ifaceBus.SubscribeAsync("order.placed", func(_ context.Context, _ event.Event) error {
		asyncCount.Add(1)
		return nil
	})

	ev := orderPlaced{
		BaseEvent: event.NewBaseEvent("order.placed"),
		OrderID:   "ord-99",
	}
	if err := dispatcher.Dispatch(context.Background(), ev); err != nil {
		t.Fatalf("Dispatch failed: %v", err)
	}
	if err := ifaceBus.Wait(context.Background()); err != nil {
		t.Fatalf("Wait failed: %v", err)
	}
	if syncSeen != "ord-99" {
		t.Fatalf("syncSeen = %q, want ord-99", syncSeen)
	}
	if asyncCount.Load() != 1 {
		t.Fatalf("asyncCount = %d, want 1", asyncCount.Load())
	}
}
