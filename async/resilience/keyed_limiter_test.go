package resilience

import (
	"testing"
	"time"
)

func TestKeyedLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	lim := NewKeyedLimiter(2, time.Minute).WithClock(func() time.Time { return now })

	if !lim.Allow("u1") || lim.Remaining("u1") != 1 {
		t.Fatal("first attempt for u1 should succeed")
	}
	if !lim.Allow("u1") || lim.Remaining("u1") != 0 {
		t.Fatal("second attempt for u1 should succeed")
	}
	if lim.Allow("u1") {
		t.Fatal("third attempt for u1 should be blocked")
	}
	if lim.RetryAfter("u1") != time.Minute {
		t.Fatalf("RetryAfter = %v, want 1m", lim.RetryAfter("u1"))
	}

	// Independent key u2 is unaffected.
	if !lim.Allow("u2") {
		t.Fatal("u2 should be independent of u1")
	}

	// Advance past window -> u1 resets.
	now = now.Add(61 * time.Second)
	if !lim.Allow("u1") {
		t.Fatal("u1 should be allowed after window reset")
	}

	lim.Reset("u1")
	if lim.Remaining("u1") != 2 {
		t.Fatalf("Remaining after Reset = %d, want 2", lim.Remaining("u1"))
	}
}
