package task

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBothAllAndRace(t *testing.T) {
	ctx := context.Background()

	a, b, err := Both(ctx,
		func(context.Context) (int, error) { return 10, nil },
		func(context.Context) (string, error) { return "ok", nil },
	)
	if err != nil || a != 10 || b != "ok" {
		t.Fatalf("Both = (%d, %q, %v)", a, b, err)
	}

	all, err := All(ctx, 2,
		func(context.Context) (int, error) { return 1, nil },
		func(context.Context) (int, error) { return 2, nil },
		func(context.Context) (int, error) { return 3, nil },
	)
	if err != nil || len(all) != 3 || all[2] != 3 {
		t.Fatalf("All = (%v, %v)", all, err)
	}

	win, err := Race(ctx,
		func(ctx context.Context) (string, error) {
			select {
			case <-time.After(50 * time.Millisecond):
				return "slow", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
		func(context.Context) (string, error) {
			return "fast", nil
		},
	)
	if err != nil || win != "fast" {
		t.Fatalf("Race = (%q, %v)", win, err)
	}

	// Panic recovery check.
	_, _, perr := Both(ctx,
		func(context.Context) (int, error) { panic("boom") },
		func(context.Context) (int, error) { return 1, errors.New("fail") },
	)
	if perr == nil {
		t.Fatal("expected error from panic and failure")
	}
}
