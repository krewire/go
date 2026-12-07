package identity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/krewire/services/auth/state"
)

// StateResetTokenStore keeps password reset tokens in a state.KV, so a
// token issued by one replica can be used on another. Only the SHA-256
// digest of a token is stored. A token is single-use: ConsumeToken removes
// it with the store's atomic Take. Issuing a token supersedes the user's
// earlier ones. Used, superseded and expired tokens all report
// ErrResetTokenInvalid.
type StateResetTokenStore struct {
	kv     state.KV
	now    func() time.Time
	prefix string
}

// NewStateResetTokenStore returns a reset token store on kv.
func NewStateResetTokenStore(kv state.KV) *StateResetTokenStore {
	return &StateResetTokenStore{kv: kv, now: time.Now, prefix: "reset:"}
}

// NewStateEmailVerificationStore returns an e-mail verification token
// store on kv, with the same semantics as NewStateResetTokenStore in a
// separate key namespace.
func NewStateEmailVerificationStore(kv state.KV) *StateResetTokenStore {
	return &StateResetTokenStore{kv: kv, now: time.Now, prefix: "verify:"}
}

// SetClock replaces the store's time source; tests use it to expire tokens.
func (s *StateResetTokenStore) SetClock(now func() time.Time) { s.now = now }

func (s *StateResetTokenStore) resetTokenKey(hashed string) string { return s.prefix + "tok:" + hashed }
func (s *StateResetTokenStore) resetUserKey(userID string) string {
	return s.prefix + "user:" + state.HashKey(userID)
}

// CreateToken implements ResetTokenStore.
func (s *StateResetTokenStore) CreateToken(ctx context.Context, userID, email string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	rawToken := hex.EncodeToString(b)
	hashed := hashToken(rawToken)
	record, err := json.Marshal(&ResetToken{
		TokenHash: hashed,
		UserID:    userID,
		Email:     email,
		ExpiresAt: s.now().UTC().Add(ttl),
	})
	if err != nil {
		return "", err
	}
	previous, err := s.kv.Get(ctx, s.resetUserKey(userID))
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		return "", fmt.Errorf("identity: reset token store: %w", err)
	}
	if err := s.kv.Put(ctx, s.resetTokenKey(hashed), string(record), ttl); err != nil {
		return "", fmt.Errorf("identity: reset token store: %w", err)
	}
	// The user's latest token is the only valid one.
	if err := s.kv.Put(ctx, s.resetUserKey(userID), hashed, ttl); err != nil {
		return "", fmt.Errorf("identity: reset token store: %w", err)
	}
	if previous != "" && previous != hashed {
		_ = s.kv.Delete(ctx, s.resetTokenKey(previous))
	}
	return rawToken, nil
}

// VerifyToken implements ResetTokenStore without consuming the token.
func (s *StateResetTokenStore) VerifyToken(ctx context.Context, rawToken string) (*ResetToken, error) {
	hashed := hashToken(rawToken)
	raw, err := s.kv.Get(ctx, s.resetTokenKey(hashed))
	if err != nil {
		return nil, s.lookupErr(err)
	}
	return s.check(ctx, raw, hashed)
}

// ConsumeToken implements ResetTokenStore: concurrent calls with the same
// token succeed at most once, on whichever replica gets there first.
func (s *StateResetTokenStore) ConsumeToken(ctx context.Context, rawToken string) (*ResetToken, error) {
	hashed := hashToken(rawToken)
	raw, err := s.kv.Take(ctx, s.resetTokenKey(hashed))
	if err != nil {
		return nil, s.lookupErr(err)
	}
	tok, err := s.check(ctx, raw, hashed)
	if err != nil {
		return nil, err
	}
	_ = s.kv.Delete(ctx, s.resetUserKey(tok.UserID))
	tok.Used = true
	return tok, nil
}

func (s *StateResetTokenStore) lookupErr(err error) error {
	if errors.Is(err, state.ErrNotFound) {
		return ErrResetTokenInvalid
	}
	return fmt.Errorf("identity: reset token store: %w", err)
}

// check decodes a stored record and rejects expired or superseded tokens.
func (s *StateResetTokenStore) check(ctx context.Context, raw, hashed string) (*ResetToken, error) {
	var tok ResetToken
	if err := json.Unmarshal([]byte(raw), &tok); err != nil || tok.TokenHash != hashed {
		return nil, ErrResetTokenInvalid
	}
	if !s.now().UTC().Before(tok.ExpiresAt) {
		return nil, ErrResetTokenInvalid
	}
	latest, err := s.kv.Get(ctx, s.resetUserKey(tok.UserID))
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		return nil, fmt.Errorf("identity: reset token store: %w", err)
	}
	if latest != hashed {
		return nil, ErrResetTokenInvalid
	}
	return &tok, nil
}

var (
	_ ResetTokenStore             = (*StateResetTokenStore)(nil)
	_ EmailVerificationTokenStore = (*StateResetTokenStore)(nil)
	_ EmailVerificationTokenStore = (*SQLResetTokenStore)(nil)
	_ EmailVerificationTokenStore = (*MemoryResetTokenStore)(nil)
)
