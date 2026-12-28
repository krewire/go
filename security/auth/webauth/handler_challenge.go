package webauth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/state"
)

func challengeKey(token string) string { return "2fa:" + state.HashKey(token) }

// putChallenge stores a pending 2FA challenge until it expires.
func (h *Handler) putChallenge(ctx context.Context, token string, c *PendingChallenge) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return h.stateStore.Put(ctx, challengeKey(token), string(data), time.Until(c.ExpiresAt))
}

// getChallenge reads a pending challenge without consuming it.
func (h *Handler) getChallenge(ctx context.Context, token string) (*PendingChallenge, error) {
	if token == "" {
		return nil, state.ErrNotFound
	}
	raw, err := h.stateStore.Get(ctx, challengeKey(token))
	if err != nil {
		return nil, err
	}
	return decodeChallenge(raw)
}

// takeChallenge removes and returns a pending challenge.
func (h *Handler) takeChallenge(ctx context.Context, token string) (*PendingChallenge, error) {
	if token == "" {
		return nil, state.ErrNotFound
	}
	raw, err := h.stateStore.Take(ctx, challengeKey(token))
	if err != nil {
		return nil, err
	}
	return decodeChallenge(raw)
}

func decodeChallenge(raw string) (*PendingChallenge, error) {
	var c PendingChallenge
	if err := json.Unmarshal([]byte(raw), &c); err != nil || c.UserID == "" {
		return nil, state.ErrNotFound
	}
	return &c, nil
}

// invalidCredentialsMessage is the single sign-in failure message.
const invalidCredentialsMessage = "Email atau password yang Anda masukkan salah."

var (
	dummyHashOnce sync.Once
	dummyHash     string
)

// dummyPasswordHash returns a valid hash of a random password, used to keep
// the cost of a sign-in for an unknown e-mail equal to a real one.
func dummyPasswordHash() string {
	dummyHashOnce.Do(func() {
		dummyHash, _ = identity.HashPassword(makeToken())
	})
	return dummyHash
}

func makeToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
