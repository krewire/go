package lock_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"pkg.krewire.com/go/async/lock"
)

func TestMemoryLockerExclusiveAcquireRenewRelease(t *testing.T) {
	ctx := context.Background()
	l := lock.NewMemoryLocker()

	lease, err := l.TryAcquire(ctx, "job:billing", 200*time.Millisecond)
	if err != nil {
		t.Fatalf("TryAcquire: %v", err)
	}
	if lease.Key() != "job:billing" || lease.Token() == "" {
		t.Fatalf("unexpected lease metadata: %+v", lease)
	}

	if _, err := l.TryAcquire(ctx, "job:billing", time.Second); !errors.Is(err, lock.ErrNotAcquired) {
		t.Fatalf("expected ErrNotAcquired, got %v", err)
	}

	if err := lease.Renew(ctx, time.Second); err != nil {
		t.Fatalf("Renew: %v", err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if err := lease.Release(ctx); !errors.Is(err, lock.ErrNotOwned) {
		t.Fatalf("expected ErrNotOwned on second release, got %v", err)
	}

	lease2, err := l.TryAcquire(ctx, "job:billing", time.Second)
	if err != nil {
		t.Fatalf("re-acquire after release: %v", err)
	}
	_ = lease2.Release(ctx)
}

func TestMemoryLockerExpiryAndBlockingAcquire(t *testing.T) {
	ctx := context.Background()
	l := lock.NewMemoryLocker()

	first, err := l.TryAcquire(ctx, "cron:cleanup", 40*time.Millisecond)
	if err != nil {
		t.Fatalf("TryAcquire: %v", err)
	}

	acquireCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	second, err := l.Acquire(acquireCtx, "cron:cleanup", time.Second, 15*time.Millisecond)
	if err != nil {
		t.Fatalf("Acquire after expiry: %v", err)
	}
	defer second.Release(ctx)

	if err := first.Renew(ctx, time.Second); !errors.Is(err, lock.ErrNotOwned) {
		t.Fatalf("expected expired token renew to fail with ErrNotOwned, got %v", err)
	}
}
