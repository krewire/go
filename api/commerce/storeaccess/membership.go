package storeaccess

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// Store identifies a store and the tenant (merchant account) that owns it.
// Both are resolved server-side from the product's own records.
type Store struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
}

func (s Store) valid() bool { return s.ID != "" && s.TenantID != "" }

// Status is a membership lifecycle state. Only StatusActive confers access.
type Status string

const (
	StatusInvited Status = "invited"
	StatusActive  Status = "active"
)

// MemberKind distinguishes human staff from agent memberships.
type MemberKind string

const (
	MemberUser  MemberKind = "user"
	MemberAgent MemberKind = "agent"
)

// Membership binds one subject to one store with one role. Removing a
// membership deletes the record; there is no cached grant to expire.
type Membership struct {
	StoreID  string     `json:"store_id"`
	TenantID string     `json:"tenant_id"`
	UserID   string     `json:"user_id"`
	Kind     MemberKind `json:"kind"`
	Role     Role       `json:"role"`
	Status   Status     `json:"status"`
	// InvitedBy is the subject that invited (or, for the founding owner,
	// created) the membership.
	InvitedBy string `json:"invited_by"`
	// DelegatedBy is the human member an agent acts for. Required for
	// agent memberships; the delegator's live role is the agent's ceiling.
	DelegatedBy string `json:"delegated_by,omitempty"`
	// ExpiresAt bounds agent memberships and pending invitations.
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SupportGrant is a platform operator's break-glass access to one store:
// time-boxed, with a mandatory reason, read-only (RoleSupport) and audited.
type SupportGrant struct {
	ID         string    `json:"id"`
	OperatorID string    `json:"operator_id"`
	StoreID    string    `json:"store_id"`
	TenantID   string    `json:"tenant_id"`
	Reason     string    `json:"reason"`
	IssuedAt   time.Time `json:"issued_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	RevokedAt  time.Time `json:"revoked_at,omitzero"`
}

// ActiveAt reports whether g is usable at now.
func (g SupportGrant) ActiveAt(now time.Time) bool {
	return g.ID != "" && g.RevokedAt.IsZero() && !now.Before(g.IssuedAt) && now.Before(g.ExpiresAt)
}

// ErrNotFound is returned by stores for a missing record.
var ErrNotFound = errors.New("storeaccess: not found")

// MembershipStore persists memberships. Guard reads it on every decision.
type MembershipStore interface {
	// Get returns the membership of userID in storeID or ErrNotFound.
	Get(ctx context.Context, storeID, userID string) (Membership, error)
	// ListForUser returns every membership of userID (any store, status).
	ListForUser(ctx context.Context, userID string) ([]Membership, error)
	// Mutate atomically replaces the memberships of storeID with fn's
	// result. fn returning an error leaves the store unchanged. SQL
	// implementations lock the store's rows (SELECT ... FOR UPDATE) so
	// invariants such as "at least one owner" hold across replicas.
	Mutate(ctx context.Context, storeID string, fn func([]Membership) ([]Membership, error)) error
}

// SupportStore persists support grants.
type SupportStore interface {
	PutSupport(ctx context.Context, g SupportGrant) error
	// ActiveSupport returns the operator's grant for storeID usable at now.
	ActiveSupport(ctx context.Context, operatorID, storeID string, now time.Time) (SupportGrant, bool, error)
	// RevokeSupport marks the grant revoked at now.
	RevokeSupport(ctx context.Context, id string, now time.Time) (SupportGrant, error)
}

// MemoryStore is the in-memory reference implementation of MembershipStore
// and SupportStore, used by tests and as the behavioural contract for SQL
// adapters. It is safe for concurrent use.
type MemoryStore struct {
	mu      sync.Mutex
	members map[string][]Membership // by store
	support map[string]SupportGrant // by ID
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{members: map[string][]Membership{}, support: map[string]SupportGrant{}}
}

func (s *MemoryStore) Get(_ context.Context, storeID, userID string) (Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.members[storeID] {
		if m.UserID == userID {
			return m, nil
		}
	}
	return Membership{}, ErrNotFound
}

func (s *MemoryStore) ListForUser(_ context.Context, userID string) ([]Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Membership
	for _, list := range s.members {
		for _, m := range list {
			if m.UserID == userID {
				out = append(out, m)
			}
		}
	}
	slices.SortFunc(out, func(a, b Membership) int { return strings.Compare(a.StoreID, b.StoreID) })
	return out, nil
}

func (s *MemoryStore) Mutate(_ context.Context, storeID string, fn func([]Membership) ([]Membership, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := fn(slices.Clone(s.members[storeID]))
	if err != nil {
		return err
	}
	s.members[storeID] = next
	return nil
}

func (s *MemoryStore) PutSupport(_ context.Context, g SupportGrant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.support[g.ID]; dup || g.ID == "" {
		return errors.New("storeaccess: support grant id must be unique")
	}
	s.support[g.ID] = g
	return nil
}

func (s *MemoryStore) ActiveSupport(_ context.Context, operatorID, storeID string, now time.Time) (SupportGrant, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.support {
		if g.OperatorID == operatorID && g.StoreID == storeID && g.ActiveAt(now) {
			return g, true, nil
		}
	}
	return SupportGrant{}, false, nil
}

func (s *MemoryStore) RevokeSupport(_ context.Context, id string, now time.Time) (SupportGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.support[id]
	if !ok {
		return SupportGrant{}, ErrNotFound
	}
	if g.RevokedAt.IsZero() {
		g.RevokedAt = now
		s.support[id] = g
	}
	return g, nil
}
