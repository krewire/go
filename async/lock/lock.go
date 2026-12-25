// Package lock provides TTL-based lease locks for coordinating exclusive work
// across goroutines, cron jobs, workers, and distributed backends.
package lock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

var (
	// ErrNotAcquired indicates a lock could not be obtained before giving up.
	ErrNotAcquired = errors.New("lock: not acquired")
	// ErrNotOwned indicates the caller no longer holds the lock token.
	ErrNotOwned = errors.New("lock: not owned")
)

// Lease represents an acquired lock owned by a unique token.
type Lease interface {
	Key() string
	Token() string
	Renew(ctx context.Context, ttl time.Duration) error
	Release(ctx context.Context) error
}

// Locker acquires exclusive TTL-bounded leases by key.
type Locker interface {
	TryAcquire(ctx context.Context, key string, ttl time.Duration) (Lease, error)
	Acquire(ctx context.Context, key string, ttl time.Duration, retryEvery time.Duration) (Lease, error)
}

type memEntry struct {
	token     string
	expiresAt time.Time
}

// MemoryLocker is an in-process Locker safe for concurrent use.
type MemoryLocker struct {
	mu      sync.Mutex
	entries map[string]memEntry
	now     func() time.Time
}

// NewMemoryLocker constructs a MemoryLocker.
func NewMemoryLocker() *MemoryLocker {
	return &MemoryLocker{
		entries: make(map[string]memEntry),
		now:     time.Now,
	}
}

func newToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// TryAcquire attempts to acquire key once without blocking.
func (l *MemoryLocker) TryAcquire(ctx context.Context, key string, ttl time.Duration) (Lease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ttl <= 0 {
		return nil, errors.New("lock: ttl must be positive")
	}
	tok, err := newToken()
	if err != nil {
		return nil, err
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if cur, ok := l.entries[key]; ok && now.Before(cur.expiresAt) {
		return nil, ErrNotAcquired
	}
	l.entries[key] = memEntry{token: tok, expiresAt: now.Add(ttl)}
	return &memLease{locker: l, key: key, token: tok}, nil
}

// Acquire polls until key is acquired or ctx is canceled.
func (l *MemoryLocker) Acquire(ctx context.Context, key string, ttl, retryEvery time.Duration) (Lease, error) {
	if retryEvery <= 0 {
		retryEvery = 25 * time.Millisecond
	}
	for {
		lease, err := l.TryAcquire(ctx, key, ttl)
		if err == nil {
			return lease, nil
		}
		if !errors.Is(err, ErrNotAcquired) {
			return nil, err
		}
		t := time.NewTimer(retryEvery)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

type memLease struct {
	locker *MemoryLocker
	key    string
	token  string
}

func (m *memLease) Key() string   { return m.key }
func (m *memLease) Token() string { return m.token }

func (m *memLease) Renew(ctx context.Context, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ttl <= 0 {
		return errors.New("lock: ttl must be positive")
	}
	now := m.locker.now()
	m.locker.mu.Lock()
	defer m.locker.mu.Unlock()
	cur, ok := m.locker.entries[m.key]
	if !ok || cur.token != m.token || !now.Before(cur.expiresAt) {
		return ErrNotOwned
	}
	cur.expiresAt = now.Add(ttl)
	m.locker.entries[m.key] = cur
	return nil
}

func (m *memLease) Release(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.locker.mu.Lock()
	defer m.locker.mu.Unlock()
	cur, ok := m.locker.entries[m.key]
	if !ok || cur.token != m.token {
		return ErrNotOwned
	}
	delete(m.locker.entries, m.key)
	return nil
}
