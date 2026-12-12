package auth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Handoff token defaults and limits.
const (
	DefaultHandoffTTL = 60 * time.Second
	MaxHandoffTTL     = 5 * time.Minute
	handoffDomain     = "krewire.handoff.v1\n"
)

// HandoffClaims is the payload of a handoff token. It is a closed struct on
// purpose (claim minimisation): it carries only what a companion application
// needs to create or match a local account, never a password, a platform
// session, an API key or free-form data.
type HandoffClaims struct {
	Audience string `json:"aud"`
	Purpose  string `json:"purpose"`
	Subject  string `json:"sub"`
	Email    string `json:"email,omitempty"`
	Name     string `json:"name,omitempty"`
	Role     string `json:"role,omitempty"`
	Plan     string `json:"plan,omitempty"`
	TenantID string `json:"tenant_id,omitempty"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
	ID       string `json:"jti"`
}

// Handoff mints and verifies short-lived, single-use, purpose-bound tokens
// of the form base64url(payload).base64url(HMAC-SHA256).
//
// The minting application sets Keys (and optionally TTL); the receiving
// application sets Keys, Audience and Replay. Missing configuration fails
// closed with ErrNotConfigured.
type Handoff struct {
	Keys     KeySet
	Audience string        // audience this application accepts
	TTL      time.Duration // default DefaultHandoffTTL, at most MaxHandoffTTL
	Replay   ReplayStore   // required to verify: tokens are single-use
	Now      func() time.Time
}

func (h *Handoff) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Mint signs c for c.Audience and c.Purpose, filling IssuedAt, Expires and a
// random ID.
func (h *Handoff) Mint(c HandoffClaims) (string, error) {
	if !h.Keys.configured() {
		return "", ErrNotConfigured
	}
	if c.Audience == "" || c.Purpose == "" || c.Subject == "" {
		return "", errors.New("auth: handoff requires audience, purpose and subject")
	}
	ttl := h.TTL
	if ttl == 0 {
		ttl = DefaultHandoffTTL
	}
	if ttl < 0 || ttl > MaxHandoffTTL {
		return "", errors.New("auth: handoff TTL must be positive and at most MaxHandoffTTL")
	}
	id, err := randomID()
	if err != nil {
		return "", err
	}
	now := h.now()
	c.IssuedAt, c.Expires, c.ID = now.Unix(), now.Add(ttl).Unix(), id
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	sig := base64.RawURLEncoding.EncodeToString(mac(h.Keys.Current, handoffDomain, payload))
	return payload + "." + sig, nil
}

// Verify checks signature, expiry, audience and purpose, then consumes the
// token's ID so a second verification fails with ErrReplayed. A token that
// fails any earlier check is not consumed. Errors are *VerifyError values.
func (h *Handoff) Verify(token, purpose string) (*HandoffClaims, error) {
	if !h.Keys.configured() || h.Audience == "" || h.Replay == nil || purpose == "" {
		return nil, ErrNotConfigured
	}
	payload, sigText, ok := strings.Cut(token, ".")
	if !ok || payload == "" || strings.Contains(sigText, ".") {
		return nil, ErrMalformed
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigText)
	if err != nil {
		return nil, ErrMalformed
	}
	now := h.now()
	if !h.Keys.verifyMAC(now, handoffDomain, payload, sig) {
		return nil, ErrBadSignature
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, ErrMalformed
	}
	var c HandoffClaims
	if json.Unmarshal(raw, &c) != nil || c.ID == "" || c.Expires == 0 {
		return nil, ErrMalformed
	}
	if now.Unix() >= c.Expires || c.Expires-c.IssuedAt > int64(MaxHandoffTTL/time.Second) {
		return nil, ErrExpired
	}
	if c.Audience != h.Audience {
		return nil, ErrWrongAudience
	}
	if c.Purpose != purpose {
		return nil, ErrWrongPurpose
	}
	if h.Replay.Seen(c.ID, time.Unix(c.Expires, 0)) {
		return nil, ErrReplayed
	}
	return &c, nil
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
