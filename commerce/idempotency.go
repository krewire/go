package commerce

import (
	"context"
	"net/url"
	"strings"
	"sync"
)

// IdempotencyKey identifies one processed provider state change. It is derived
// from the provider name, the provider transaction ID and the payment status.
type IdempotencyKey string

// NewIdempotencyKey builds the key "<provider>:<transaction>:<status>". Each
// part is query-escaped so a ':' inside an ID cannot forge another key.
func NewIdempotencyKey(provider, transactionID string, status PaymentStatus) IdempotencyKey {
	parts := []string{provider, transactionID, string(status)}
	for i, p := range parts {
		parts[i] = url.QueryEscape(p)
	}
	return IdempotencyKey(strings.Join(parts, ":"))
}

// ProcessedStore remembers which idempotency keys have been processed.
// Core ships MemoryProcessedStore; durable implementations live in krewire/hub.
type ProcessedStore interface {
	// Seen reports whether key has been claimed.
	Seen(ctx context.Context, key IdempotencyKey) (bool, error)
	// Claim atomically records key. It returns true only for the first caller,
	// which must then apply the decision (for SQL: INSERT … ON CONFLICT DO NOTHING).
	Claim(ctx context.Context, key IdempotencyKey) (bool, error)
	// Release forgets key so a later notification can be processed again.
	// Call it when applying a claimed decision fails.
	Release(ctx context.Context, key IdempotencyKey) error
}

// MemoryProcessedStore is a process-local ProcessedStore for tests and single
// instance deployments. The zero value is ready to use.
type MemoryProcessedStore struct {
	mu   sync.Mutex
	keys map[IdempotencyKey]struct{}
}

// NewMemoryProcessedStore returns an empty in-memory store.
func NewMemoryProcessedStore() *MemoryProcessedStore {
	return &MemoryProcessedStore{}
}

// Seen implements ProcessedStore.
func (s *MemoryProcessedStore) Seen(_ context.Context, key IdempotencyKey) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.keys[key]
	return ok, nil
}

// Claim implements ProcessedStore.
func (s *MemoryProcessedStore) Claim(_ context.Context, key IdempotencyKey) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.keys[key]; ok {
		return false, nil
	}
	if s.keys == nil {
		s.keys = make(map[IdempotencyKey]struct{})
	}
	s.keys[key] = struct{}{}
	return true, nil
}

// Release implements ProcessedStore.
func (s *MemoryProcessedStore) Release(_ context.Context, key IdempotencyKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.keys, key)
	return nil
}
