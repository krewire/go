package workflow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/krewire/krewire/storage"
)

func TestDurableWorkflowReplayAndSleep(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

	kv := storage.NewMemoryKV()
	store := NewKVStore(kv, "")
	engine := NewEngine(store).WithClock(func() time.Time { return now })

	var welcomeCalls, countCalls, tipsCalls int

	onboard := func(run *Run) error {
		if err := run.Do("welcome", func(context.Context) error {
			welcomeCalls++
			return nil
		}); err != nil {
			return err
		}

		if err := run.Sleep("wait-3-days", 72*time.Hour); err != nil {
			return err
		}

		projects, err := Step(run, "count-projects", func(context.Context) (int, error) {
			countCalls++
			return 0, nil
		})
		if err != nil || projects > 0 {
			return err
		}

		return run.Do("send-tips", func(context.Context) error {
			tipsCalls++
			return nil
		})
	}

	// First execution runs welcome and suspends at Sleep.
	err := engine.Execute(ctx, "onboard-u1", "onboard", onboard)
	if !errors.Is(err, ErrSuspended) {
		t.Fatalf("expected ErrSuspended, got %v", err)
	}
	if welcomeCalls != 1 || countCalls != 0 || tipsCalls != 0 {
		t.Fatalf("unexpected calls after suspend: (%d, %d, %d)", welcomeCalls, countCalls, tipsCalls)
	}

	// Before deadline, ListReady must return empty.
	ready, err := store.ListReady(ctx, now.Add(24*time.Hour))
	if err != nil || len(ready) != 0 {
		t.Fatalf("expected 0 ready runs, got %d, %v", len(ready), err)
	}

	// Advance clock past 72h -> ListReady returns run, Execute replays without re-running welcome.
	now = now.Add(73 * time.Hour)
	ready, err = store.ListReady(ctx, now)
	if err != nil || len(ready) != 1 || ready[0].RunID != "onboard-u1" {
		t.Fatalf("expected onboard-u1 ready, got %+v, %v", ready, err)
	}

	if err := engine.Execute(ctx, "onboard-u1", "onboard", onboard); err != nil {
		t.Fatalf("Execute resume: %v", err)
	}
	if welcomeCalls != 1 || countCalls != 1 || tipsCalls != 1 {
		t.Fatalf("unexpected calls after resume: (%d, %d, %d)", welcomeCalls, countCalls, tipsCalls)
	}

	st, ok, err := engine.State(ctx, "onboard-u1")
	if err != nil || !ok || st.Status != StatusCompleted {
		t.Fatalf("final state = (%+v, %v, %v)", st, ok, err)
	}
}
