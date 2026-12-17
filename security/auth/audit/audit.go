package audit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Event represents an immutable security and governance audit trail entry.
//
// Every event answers who (ActorID, and Provenance for delegated toolchain
// work), did what (Action on Resource/TargetID), for which tenant
// (TenantID), when (Timestamp), from where (Source, IPAddress, UserAgent)
// and with which outcome (Status: OutcomeSuccess, OutcomeFailure or
// OutcomeDenied). Seq, PrevHash and Hash are the integrity metadata set by
// the ledger on Record; callers leave them empty.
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
	// Source names the component or channel that produced the event, for
	// example "webauth", "pat", "delegation" or "cli".
	Source string `json:"source,omitempty"`
	// Provenance is the human -> toolchain -> agent chain behind the
	// action, when it was executed on someone's behalf.
	Provenance *Provenance `json:"provenance,omitempty"`
	// Seq is the event's position in the ledger's hash chain (from 1).
	Seq int64 `json:"seq,omitempty"`
	// PrevHash is the Hash of the event at Seq-1 ("" for the first).
	PrevHash string `json:"prev_hash,omitempty"`
	// Hash covers every other field and PrevHash; see docs/architecture.md.
	Hash string `json:"hash,omitempty"`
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

// ChainedLedger is a Ledger with append-only, tamper-evident storage: the
// only write is Record, which links each event to its predecessor by hash.
// Verify recomputes the chain and reports the first modified, removed or
// reordered event; checkpoints recorded elsewhere also detect truncation of
// the tail. MemoryLedger and SQLAuditLedger implement it.
type ChainedLedger interface {
	Ledger
	// Head returns the latest chain position.
	Head(ctx context.Context) (Checkpoint, error)
	// Verify checks the whole chain, and that it contains every checkpoint.
	Verify(ctx context.Context, checkpoints ...Checkpoint) (VerifyReport, error)
}

// AuditLogger defines the contract for recording audit trail events.
type AuditLogger interface {
	Record(ctx context.Context, event *Event) error
}

// MemoryLedger implements ChainedLedger in memory. It is process-local and
// lost on restart: development and single-process mode only. Use
// SQLAuditLedger for durable audit history.
type MemoryLedger struct {
	mu     sync.RWMutex
	events []*Event
	chain  chainer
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
	event.Seq = int64(len(l.events)) + 1
	event.PrevHash = ""
	if n := len(l.events); n > 0 {
		event.PrevHash = l.events[n-1].Hash
	}
	if err := l.chain.seal(event, encodeMeta(event.Metadata), encodeProvenance(event.Provenance)); err != nil {
		return err
	}

	l.events = append(l.events, event)
	return nil
}

// SetHMACKey keys the hash chain for events recorded from now on.
func (l *MemoryLedger) SetHMACKey(key []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.chain = chainer{key: append([]byte(nil), key...)}
}

// Head implements ChainedLedger.
func (l *MemoryLedger) Head(_ context.Context) (Checkpoint, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if n := len(l.events); n > 0 {
		return Checkpoint{Seq: l.events[n-1].Seq, Hash: l.events[n-1].Hash}, nil
	}
	return Checkpoint{}, nil
}

// Verify implements ChainedLedger.
func (l *MemoryLedger) Verify(_ context.Context, checkpoints ...Checkpoint) (VerifyReport, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	v := newVerifier(l.chain.key, checkpoints)
	for _, ev := range l.events {
		if err := v.next(ev, encodeMeta(ev.Metadata), encodeProvenance(ev.Provenance)); err != nil {
			return v.report, err
		}
	}
	return v.finish()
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

var _ ChainedLedger = (*MemoryLedger)(nil)
