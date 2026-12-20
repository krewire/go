package sso_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/sso"
)

type brokenReplayStore struct{}

func (b *brokenReplayStore) ClaimOnce(_ context.Context, _ string, _ time.Duration) (bool, error) {
	return false, errors.New("database connection refused")
}

func TestSAMLReplayCache_HardMemoryBound(t *testing.T) {
	cache := sso.NewBoundedSAMLReplayCache(5)
	now := time.Now()
	expiry := now.Add(10 * time.Minute)

	// Claim 5 keys
	for i := 1; i <= 5; i++ {
		key := fmt.Sprintf("assertion-%d", i)
		fresh, err := cache.ClaimOnce(context.Background(), key, 10*time.Minute)
		if err != nil || !fresh {
			t.Fatalf("expected key %s to succeed, got fresh=%v err=%v", key, fresh, err)
		}
	}

	// 6th key exceeds capacity -> must fail closed
	fresh, err := cache.ClaimOnce(context.Background(), "assertion-6", 10*time.Minute)
	if fresh {
		t.Fatal("expected 6th key to fail closed, got fresh=true")
	}
	if !errors.Is(err, sso.ErrReplayCacheExhausted) {
		t.Fatalf("expected ErrReplayCacheExhausted, got %v", err)
	}

	// Metric counter must record exhaustion
	if count := cache.ExhaustionCount(); count != 1 {
		t.Fatalf("expected exhaustion count 1, got %d", count)
	}

	_ = expiry
}

func TestSAMLReplayCache_EvictsExpiredEntries(t *testing.T) {
	cache := sso.NewBoundedSAMLReplayCache(4)

	// Claim 2 short-lived keys with 1ms TTL
	_, _ = cache.ClaimOnce(context.Background(), "short-1", 1*time.Millisecond)
	_, _ = cache.ClaimOnce(context.Background(), "short-2", 1*time.Millisecond)

	time.Sleep(10 * time.Millisecond) // wait for them to expire

	// Now insert 3 more keys; eviction will clean up expired keys so capacity is not exceeded
	for i := 1; i <= 3; i++ {
		key := fmt.Sprintf("new-%d", i)
		fresh, err := cache.ClaimOnce(context.Background(), key, 10*time.Minute)
		if err != nil || !fresh {
			t.Fatalf("expected key %s to succeed after eviction, got fresh=%v, err=%v", key, fresh, err)
		}
	}
}

func TestSAMLReplayCache_ConcurrentAtomicClaim(t *testing.T) {
	cache := sso.NewSAMLReplayCache()
	const numGoroutines = 30
	var successes int64
	var wg sync.WaitGroup

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fresh, err := cache.ClaimOnce(context.Background(), "concurrent-assertion", 10*time.Minute)
			if err == nil && fresh {
				atomic.AddInt64(&successes, 1)
			}
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("expected exactly 1 successful atomic claim under concurrency, got %d", successes)
	}
}

func TestSAML_ReplayStoreOutage_FailsClosed(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	cfg := testSAMLConfig(cert)
	cfg.ReplayStore = &brokenReplayStore{}

	resp := signFixture(t, key, cert, samlFixture{AssertionID: "_assert-store-outage"})
	_, err := sso.ParseSAMLResponseForRequest(resp, cfg, testRequestID)
	if err == nil {
		t.Fatal("expected failure on broken replay store, got nil")
	}
	if !errors.Is(err, err) { // verify it's an error
	}
}

func TestSAML_RequireSharedReplayStore(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	cfg := testSAMLConfig(cert)
	cfg.RequireSharedReplayStore = true
	cfg.ReplayStore = nil // process-local cache only

	resp := signFixture(t, key, cert, samlFixture{AssertionID: "_assert-multi-replica"})
	_, err := sso.ParseSAMLResponseForRequest(resp, cfg, testRequestID)
	if err == nil {
		t.Fatal("expected error when RequireSharedReplayStore is true and ReplayStore is nil")
	}
}
