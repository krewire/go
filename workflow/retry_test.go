package workflow

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDoWithRetryAndRecoverReady(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

	store := NewMemoryStore()
	engine := NewEngine(store).WithClock(func() time.Time { return now })

	attempts := 0
	completed := false
	wf := func(run *Run) error {
		if err := run.DoWithRetry("flaky-api", 3, time.Millisecond, func(context.Context) error {
			attempts++
			if attempts < 2 {
				return errors.New("temporary")
			}
			return nil
		}); err != nil {
			return err
		}
		if err := run.Sleep("cooldown", time.Hour); err != nil {
			return err
		}
		completed = true
		return nil
	}

	if err := engine.Execute(ctx, "wf-1", "sync", wf); !errors.Is(err, ErrSuspended) {
		t.Fatalf("expected ErrSuspended, got %v", err)
	}
	if attempts != 2 || completed {
		t.Fatalf("attempts=%d completed=%v", attempts, completed)
	}

	now = now.Add(2 * time.Hour)
	resumed, err := engine.RecoverReady(ctx, map[string]func(*Run) error{
		"sync": wf,
	})
	if err != nil || resumed != 1 || !completed {
		t.Fatalf("RecoverReady = (%d, %v), completed=%v", resumed, err, completed)
	}
}
