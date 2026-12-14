package queue

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDispatchAfterAndDLQ(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	dlq := NewDLQDriver(NewMemoryDriver(), time.Millisecond, 10*time.Millisecond)
	w := NewWorker(dlq)
	w.now = func() time.Time { return now }

	w.Register("always_fail", func(context.Context, []byte) error {
		return errors.New("permanent failure")
	})

	if err := w.DispatchAfter(ctx, "always_fail", nil, 30*time.Second); err != nil {
		t.Fatalf("DispatchAfter: %v", err)
	}
	// Not ready yet before 30s.
	if ok, err := w.ProcessOne(ctx); err != nil || ok {
		t.Fatalf("expected not ready before delay, got (%v, %v)", ok, err)
	}

	// Advance past 30s and exhaust 3 attempts.
	now = now.Add(31 * time.Second)
	for i := 0; i < 3; i++ {
		_, _ = w.ProcessOne(ctx)
		now = now.Add(time.Second)
	}

	dead, err := dlq.DeadLettered(ctx)
	if err != nil || len(dead) != 1 || dead[0].Name != "always_fail" {
		t.Fatalf("DeadLettered = (%+v, %v)", dead, err)
	}
}
