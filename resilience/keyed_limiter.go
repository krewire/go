package resilience

import (
	"sync"
	"time"
)

type keyBucket struct {
	count   int
	resetAt time.Time
}

// KeyedLimiter enforces a fixed-window attempt limit per arbitrary string key
// (e.g. user ID, IP, email, or job key).
type KeyedLimiter struct {
	mu          sync.Mutex
	maxAttempts int
	window      time.Duration
	buckets     map[string]keyBucket
	now         func() time.Time
}

// NewKeyedLimiter creates a KeyedLimiter allowing maxAttempts per window for each key.
func NewKeyedLimiter(maxAttempts int, window time.Duration) *KeyedLimiter {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	return &KeyedLimiter{
		maxAttempts: maxAttempts,
		window:      window,
		buckets:     make(map[string]keyBucket),
		now:         func() time.Time { return time.Now().UTC() },
	}
}

// WithClock overrides the clock used by KeyedLimiter (useful in tests).
func (l *KeyedLimiter) WithClock(fn func() time.Time) *KeyedLimiter {
	if fn != nil {
		l.now = fn
	}
	return l
}

// Allow consumes one attempt for key and reports whether it is permitted.
func (l *KeyedLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok || !now.Before(b.resetAt) {
		l.buckets[key] = keyBucket{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if b.count >= l.maxAttempts {
		return false
	}
	b.count++
	l.buckets[key] = b
	return true
}

// Remaining returns how many attempts remain for key in the current window.
func (l *KeyedLimiter) Remaining(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok || !now.Before(b.resetAt) {
		return l.maxAttempts
	}
	rem := l.maxAttempts - b.count
	if rem < 0 {
		return 0
	}
	return rem
}

// RetryAfter returns the duration until key's current window resets (0 if not limited).
func (l *KeyedLimiter) RetryAfter(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok || !now.Before(b.resetAt) || b.count < l.maxAttempts {
		return 0
	}
	return b.resetAt.Sub(now)
}

// Reset clears the attempt counter for key.
func (l *KeyedLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}
