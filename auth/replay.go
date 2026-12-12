package auth

import (
	"sync"
	"time"
)

// ReplayStore records single-use identifiers (handoff jti, request nonces).
//
// Seen atomically records id until the given time and reports whether it was
// already recorded and still live. An empty id counts as seen, so callers
// fail closed. Persistent implementations (Redis, Postgres) live in hub; an
// adapter for sec.NonceTracker is sec.ReplayStoreFromTracker.
type ReplayStore interface {
	Seen(id string, until time.Time) bool
}

// DefaultReplayCapacity bounds a MemoryReplayStore created with
// NewMemoryReplayStore.
const DefaultReplayCapacity = 1 << 20

// MemoryReplayStore is an in-process ReplayStore safe for concurrent use. It
// suits a single instance; multi-instance deployments need a shared store.
type MemoryReplayStore struct {
	mu       sync.Mutex
	entries  map[string]time.Time
	capacity int
	ops      int
	now      func() time.Time
}

// NewMemoryReplayStore returns a store holding at most DefaultReplayCapacity
// live identifiers. When full, Seen reports true (fail closed) until expired
// identifiers can be evicted.
func NewMemoryReplayStore() *MemoryReplayStore {
	return &MemoryReplayStore{entries: make(map[string]time.Time), capacity: DefaultReplayCapacity, now: time.Now}
}

// Seen implements ReplayStore.
func (m *MemoryReplayStore) Seen(id string, until time.Time) bool {
	if id == "" {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if exp, ok := m.entries[id]; ok && now.Before(exp) {
		return true
	}
	m.ops++
	if m.ops%256 == 0 || len(m.entries) >= m.capacity {
		m.sweep(now)
	}
	if len(m.entries) >= m.capacity {
		return true
	}
	m.entries[id] = until
	return false
}

// Len returns the number of recorded identifiers, expired ones included.
func (m *MemoryReplayStore) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

func (m *MemoryReplayStore) sweep(now time.Time) {
	for k, exp := range m.entries {
		if !now.Before(exp) {
			delete(m.entries, k)
		}
	}
}
