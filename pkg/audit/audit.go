package audit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Event represents an immutable security and governance audit trail entry.
type Event struct {
	ID        string                 `json:"id"`
	Timestamp time.Time              `json:"timestamp"`
	ActorID   string                 `json:"actor_id"`
	TenantID  string                 `json:"tenant_id"`
	Action    string                 `json:"action"`   // e.g. "auth.login", "user.create", "app.deploy"
	Resource  string                 `json:"resource"` // e.g. "auth", "users", "apps"
	TargetID  string                 `json:"target_id,omitempty"`
	Status    string                 `json:"status"` // "success", "failure"
	IPAddress string                 `json:"ip_address,omitempty"`
	UserAgent string                 `json:"user_agent,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

// Filter defines query parameters for searching audit events.
type Filter struct {
	TenantID string
	ActorID  string
	Action   string
	Since    time.Time
	Limit    int
}

// Ledger defines the contract for recording and searching audit trails.
type Ledger interface {
	Record(ctx context.Context, event *Event) error
	Query(ctx context.Context, filter Filter) ([]*Event, error)
}

// AuditLogger defines the contract for recording audit trail events.
type AuditLogger interface {
	Record(ctx context.Context, event *Event) error
}

// MemoryLedger implements Ledger in memory for testing and development.
type MemoryLedger struct {
	mu     sync.RWMutex
	events []*Event
}

// NewMemoryLedger creates an in-memory audit ledger.
func NewMemoryLedger() *MemoryLedger {
	return &MemoryLedger{}
}

func (l *MemoryLedger) Record(_ context.Context, event *Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if event.ID == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		event.ID = hex.EncodeToString(b)
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	l.events = append(l.events, event)
	return nil
}

func (l *MemoryLedger) Query(_ context.Context, filter Filter) ([]*Event, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var res []*Event
	for i := len(l.events) - 1; i >= 0; i-- {
		ev := l.events[i]
		if filter.TenantID != "" && ev.TenantID != filter.TenantID {
			continue
		}
		if filter.ActorID != "" && ev.ActorID != filter.ActorID {
			continue
		}
		if filter.Action != "" && ev.Action != filter.Action {
			continue
		}
		if !filter.Since.IsZero() && ev.Timestamp.Before(filter.Since) {
			continue
		}

		res = append(res, ev)
		if filter.Limit > 0 && len(res) >= filter.Limit {
			break
		}
	}

	return res, nil
}

var _ Ledger = (*MemoryLedger)(nil)
