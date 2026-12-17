package whatsapp

import (
	"context"
	"sync"
	"time"
)

// AutoReplyPolicy lets agents send replies without a human. It is off
// unless a human enables it for the store; every change is evidence.
type AutoReplyPolicy struct {
	StoreID   string    `json:"store_id"`
	Enabled   bool      `json:"enabled"`
	ChangedBy string    `json:"changed_by,omitempty"`
	ChangedAt time.Time `json:"changed_at,omitzero"`
	Reason    string    `json:"reason,omitempty"`
}

// PolicyStore persists auto-reply policies. A missing policy is the zero
// (disabled) policy, not an error.
type PolicyStore interface {
	GetPolicy(ctx context.Context, storeID string) (AutoReplyPolicy, error)
	PutPolicy(ctx context.Context, p AutoReplyPolicy) error
}

// EvidenceKind names a recorded automated action.
type EvidenceKind string

const (
	EvidencePolicyChanged     EvidenceKind = "auto_reply_policy_changed"
	EvidenceAutomatedSend     EvidenceKind = "automated_send"
	EvidenceBroadcastApproved EvidenceKind = "broadcast_approved"
	EvidenceBroadcastLaunched EvidenceKind = "broadcast_launched"
)

// Evidence is an append-only record of a policy change or an automated
// send, written before the action takes effect.
type Evidence struct {
	Kind           EvidenceKind      `json:"kind"`
	StoreID        string            `json:"store_id"`
	Actor          Staff             `json:"actor"`
	ConversationID string            `json:"conversation_id,omitempty"`
	MessageID      string            `json:"message_id,omitempty"`
	BroadcastID    string            `json:"broadcast_id,omitempty"`
	Policy         *AutoReplyPolicy  `json:"policy,omitempty"`
	Detail         map[string]string `json:"detail,omitempty"`
	At             time.Time         `json:"at"`
}

// EvidenceSink records evidence (an audit log, a sec evidence store). An
// error refuses the action: automated sends are never unrecorded.
type EvidenceSink interface {
	Record(ctx context.Context, e Evidence) error
}

// MemoryEvidence is an in-process EvidenceSink for tests.
type MemoryEvidence struct {
	mu      sync.Mutex
	records []Evidence
	// Err, when set, fails every Record.
	Err error
}

// Record implements EvidenceSink.
func (m *MemoryEvidence) Record(_ context.Context, e Evidence) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	m.records = append(m.records, e)
	return nil
}

// Records returns a copy of the evidence, oldest first.
func (m *MemoryEvidence) Records() []Evidence {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Evidence(nil), m.records...)
}
