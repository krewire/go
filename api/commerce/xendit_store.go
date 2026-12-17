package commerce

import (
	"context"
	"errors"
	"sync"
)

// XenditSessionStore remembers which payment_session_id values were created
// for each reference_id. Xendit's session API documents no lookup by
// reference_id, while orders, Settle and OrderStore know only the merchant's
// own invoice ID, so the adapter keeps the link here and Xendit identifiers
// stay out of the order model. Use a durable implementation in production:
// status queries for older orders need it after a restart or a migration.
type XenditSessionStore interface {
	// AddSession appends sessionID to referenceID's sessions.
	AddSession(ctx context.Context, referenceID, sessionID string) error
	// Sessions returns referenceID's session IDs, oldest first.
	Sessions(ctx context.Context, referenceID string) ([]string, error)
}

// ErrXenditSessionUnknown is matched (errors.Is) when no session is stored
// for a reference_id.
var ErrXenditSessionUnknown = errors.New("commerce: no xendit session recorded for this reference_id")

// MemoryXenditSessionStore is a process-local XenditSessionStore for tests
// and development. The zero value is ready to use.
type MemoryXenditSessionStore struct {
	mu   sync.Mutex
	byID map[string][]string
}

// AddSession implements XenditSessionStore.
func (s *MemoryXenditSessionStore) AddSession(_ context.Context, referenceID, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID == nil {
		s.byID = map[string][]string{}
	}
	s.byID[referenceID] = append(s.byID[referenceID], sessionID)
	return nil
}

// Sessions implements XenditSessionStore.
func (s *MemoryXenditSessionStore) Sessions(_ context.Context, referenceID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.byID[referenceID]...), nil
}
