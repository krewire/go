package identity

import (
	"context"
	"sort"
	"sync"
	"time"

	"pkg.krewire.com/go/core/errors"
)

type MemoryTokenStore struct {
	mu     sync.RWMutex
	byHash map[string]*PersonalAccessToken
	byID   map[string]*PersonalAccessToken
}

// NewMemoryTokenStore creates an empty in-memory token store.
func NewMemoryTokenStore() *MemoryTokenStore {
	return &MemoryTokenStore{
		byHash: make(map[string]*PersonalAccessToken),
		byID:   make(map[string]*PersonalAccessToken),
	}
}

func (s *MemoryTokenStore) Create(_ context.Context, token *PersonalAccessToken) error {
	if token == nil || token.TokenHash == "" {
		return ErrTokenInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.byHash[token.TokenHash]; exists {
		return errs.FailureError("identity: personal access token already exists")
	}
	if token.ID == "" {
		token.ID = "pat_" + NewSessionID()[:32]
	}
	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now().UTC()
	}
	if token.Prefix == "" {
		token.Prefix = token.ID
	}

	stored := token.clone()
	s.byHash[stored.TokenHash] = stored
	s.byID[stored.ID] = stored
	return nil
}

func (s *MemoryTokenStore) GetByHash(_ context.Context, tokenHash string) (*PersonalAccessToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pat, ok := s.byHash[tokenHash]
	if !ok {
		return nil, ErrTokenNotFound
	}
	return pat.clone(), nil
}

func (s *MemoryTokenStore) ListByUser(_ context.Context, userID string) ([]*PersonalAccessToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var tokens []*PersonalAccessToken
	for _, pat := range s.byID {
		if pat.UserID == userID {
			tokens = append(tokens, pat.clone())
		}
	}

	// Newest first, with the ID as a deterministic tie-break because map
	// iteration order is undefined.
	sort.Slice(tokens, func(i, j int) bool {
		if tokens[i].CreatedAt.Equal(tokens[j].CreatedAt) {
			return tokens[i].ID < tokens[j].ID
		}
		return tokens[i].CreatedAt.After(tokens[j].CreatedAt)
	})

	return tokens, nil
}

func (s *MemoryTokenStore) Revoke(_ context.Context, tokenID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	pat, ok := s.byID[tokenID]
	if !ok {
		return ErrTokenNotFound
	}
	if pat.RevokedAt != nil {
		return nil
	}

	now := time.Now().UTC()
	pat.RevokedAt = &now
	return nil
}

func (s *MemoryTokenStore) UpdateLastUsed(_ context.Context, tokenID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	pat, ok := s.byID[tokenID]
	if !ok {
		return ErrTokenNotFound
	}

	used := at.UTC()
	pat.LastUsedAt = &used
	return nil
}

var _ TokenStore = (*MemoryTokenStore)(nil)

// TokenEvent describes a personal access token lifecycle event for audit logging.
