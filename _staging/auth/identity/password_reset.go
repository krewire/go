package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

var (
	ErrResetTokenInvalid = errors.New("identity: password reset token is invalid or expired")
	ErrResetTokenUsed    = errors.New("identity: password reset token has already been used")
)

// ResetToken represents a time-limited token for password recovery.
type ResetToken struct {
	TokenHash string    `json:"token_hash"`
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expires_at"`
	Used      bool      `json:"used"`
}

// ResetTokenStore defines the persistence interface for password reset tokens.
type ResetTokenStore interface {
	CreateToken(ctx context.Context, userID, email string, ttl time.Duration) (rawToken string, err error)
	VerifyToken(ctx context.Context, rawToken string) (*ResetToken, error)
	ConsumeToken(ctx context.Context, rawToken string) (*ResetToken, error)
}

// EmailVerificationTokenStore persists single-use e-mail verification
// tokens. It has the ResetTokenStore contract: CreateToken supersedes the
// user's earlier tokens, VerifyToken checks without consuming, and
// ConsumeToken succeeds at most once per token across every replica that
// shares the store. NewSQLEmailVerificationStore and
// NewStateEmailVerificationStore are the durable implementations; a
// MemoryResetTokenStore works for tests and single-process development.
type EmailVerificationTokenStore interface {
	CreateToken(ctx context.Context, userID, email string, ttl time.Duration) (rawToken string, err error)
	VerifyToken(ctx context.Context, rawToken string) (*ResetToken, error)
	ConsumeToken(ctx context.Context, rawToken string) (*ResetToken, error)
}

// MemoryResetTokenStore stores reset tokens in memory. It is process-local
// (development and single-process mode only).
type MemoryResetTokenStore struct {
	mu     sync.RWMutex
	tokens map[string]*ResetToken // keyed by sha256(rawToken)
}

// NewMemoryResetTokenStore creates a reset token store.
func NewMemoryResetTokenStore() *MemoryResetTokenStore {
	return &MemoryResetTokenStore{
		tokens: make(map[string]*ResetToken),
	}
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *MemoryResetTokenStore) CreateToken(_ context.Context, userID, email string, ttl time.Duration) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Invalidate any older unused tokens for this user
	for _, tok := range s.tokens {
		if tok.UserID == userID && !tok.Used {
			tok.Used = true
		}
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	rawToken := hex.EncodeToString(b)
	hashed := hashToken(rawToken)

	if ttl <= 0 {
		ttl = 15 * time.Minute
	}

	record := &ResetToken{
		TokenHash: hashed,
		UserID:    userID,
		Email:     email,
		ExpiresAt: time.Now().UTC().Add(ttl),
		Used:      false,
	}

	s.tokens[hashed] = record
	return rawToken, nil
}

func (s *MemoryResetTokenStore) VerifyToken(_ context.Context, rawToken string) (*ResetToken, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	hashed := hashToken(rawToken)
	tok, ok := s.tokens[hashed]
	if !ok || time.Now().UTC().After(tok.ExpiresAt) {
		return nil, ErrResetTokenInvalid
	}
	if tok.Used {
		return nil, ErrResetTokenUsed
	}

	copyTok := *tok
	return &copyTok, nil
}

func (s *MemoryResetTokenStore) ConsumeToken(_ context.Context, rawToken string) (*ResetToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	hashed := hashToken(rawToken)
	tok, ok := s.tokens[hashed]
	if !ok || time.Now().UTC().After(tok.ExpiresAt) {
		return nil, ErrResetTokenInvalid
	}
	if tok.Used {
		return nil, ErrResetTokenUsed
	}

	tok.Used = true
	copyTok := *tok
	return &copyTok, nil
}
