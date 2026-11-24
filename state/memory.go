package state

import (
	"context"
	"sync"
	"time"
)

// Memory is a process-local Store. It is the default and suits a single
// replica; several replicas each keep their own counters and claims.
type Memory struct {
	mu        sync.Mutex
	entries   map[string]*memEntry
	now       func() time.Time
	lastSweep time.Time
}

type memEntry struct {
	value   string
	count   int64
	expires time.Time
}

// memSweepEvery bounds how often expired entries are dropped; memSweepSize
// forces a sweep once the map grows past it.
const (
	memSweepEvery = time.Minute
	memSweepSize  = 10_000
)

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{entries: make(map[string]*memEntry), now: time.Now}
}

// SetClock replaces the store's clock; it exists for tests.
func (m *Memory) SetClock(now func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

// Len returns the number of entries held, including expired ones that have
// not been swept yet.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

// live returns the unexpired entry for key. Callers hold m.mu.
func (m *Memory) live(key string, now time.Time) *memEntry {
	e, ok := m.entries[key]
	if !ok {
		return nil
	}
	if !now.Before(e.expires) {
		delete(m.entries, key)
		return nil
	}
	return e
}

// maybeSweep drops expired entries periodically. Callers hold m.mu.
func (m *Memory) maybeSweep(now time.Time) {
	if len(m.entries) < memSweepSize && now.Sub(m.lastSweep) < memSweepEvery {
		return
	}
	m.lastSweep = now
	for k, e := range m.entries {
		if !now.Before(e.expires) {
			delete(m.entries, k)
		}
	}
}

// Incr implements Counter.
func (m *Memory) Incr(_ context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.maybeSweep(now)
	e := m.live(key, now)
	if e == nil {
		e = &memEntry{expires: now.Add(clampTTL(window))}
		m.entries[key] = e
	}
	e.count++
	return e.count, e.expires.Sub(now), nil
}

// Count implements Counter.
func (m *Memory) Count(_ context.Context, key string) (int64, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if e := m.live(key, now); e != nil {
		return e.count, e.expires.Sub(now), nil
	}
	return 0, 0, nil
}

// ClaimOnce implements Claimer.
func (m *Memory) ClaimOnce(_ context.Context, key string, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.maybeSweep(now)
	if m.live(key, now) != nil {
		return false, nil
	}
	m.entries[key] = &memEntry{expires: now.Add(clampTTL(ttl))}
	return true, nil
}

// Put implements KV.
func (m *Memory) Put(_ context.Context, key, value string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.maybeSweep(now)
	m.entries[key] = &memEntry{value: value, expires: now.Add(clampTTL(ttl))}
	return nil
}

// Get implements KV.
func (m *Memory) Get(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.live(key, m.now()); e != nil {
		return e.value, nil
	}
	return "", ErrNotFound
}

// Take implements KV.
func (m *Memory) Take(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.live(key, m.now())
	if e == nil {
		return "", ErrNotFound
	}
	delete(m.entries, key)
	return e.value, nil
}

// Delete implements Counter and KV.
func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, key)
	return nil
}

var _ Store = (*Memory)(nil)
