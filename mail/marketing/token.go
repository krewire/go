package marketing

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

// Purpose binds a token to one action, so a confirmation token cannot
// unsubscribe and an unsubscribe token cannot confirm.
type Purpose string

const (
	PurposeConfirm     Purpose = "confirm"
	PurposeUnsubscribe Purpose = "unsubscribe"
)

// MinKeyLen is the shortest accepted signing key.
const MinKeyLen = 32

// Claims is what a token carries. Campaign is attribution only: an
// unsubscribe always applies to the whole account.
type Claims struct {
	Purpose  Purpose `json:"p"`
	Account  string  `json:"a"`
	Email    string  `json:"e"`
	Campaign string  `json:"c,omitempty"`
	Expires  int64   `json:"x,omitempty"`
}

// Signer issues and verifies HMAC-SHA256 tokens. Tokens are opaque,
// URL-safe and need no login or server-side session to verify.
type Signer struct {
	key []byte
}

// NewSigner returns a Signer; the key must hold at least MinKeyLen bytes.
func NewSigner(key []byte) (*Signer, error) {
	if len(key) < MinKeyLen {
		return nil, ErrInvalidInput
	}
	return &Signer{key: append([]byte(nil), key...)}, nil
}

func (s *Signer) mac(payload string) []byte {
	h := hmac.New(sha256.New, s.key)
	h.Write([]byte("krewire.mail.marketing.v1\x00"))
	h.Write([]byte(payload))
	return h.Sum(nil)
}

// Sign returns a token for the claims. A zero ttl never expires, which suits
// unsubscribe links that must keep working in old mail.
func (s *Signer) Sign(c Claims, now time.Time, ttl time.Duration) string {
	if ttl > 0 {
		c.Expires = now.Add(ttl).Unix()
	}
	b, _ := json.Marshal(c)
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + base64.RawURLEncoding.EncodeToString(s.mac(p))
}

// Verify checks the signature, the purpose and the expiry.
func (s *Signer) Verify(token string, purpose Purpose, now time.Time) (Claims, error) {
	p, sig, ok := strings.Cut(token, ".")
	if !ok || p == "" {
		return Claims{}, ErrInvalidToken
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(p)) {
		return Claims{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil || c.Purpose != purpose || c.Account == "" || c.Email == "" {
		return Claims{}, ErrInvalidToken
	}
	if c.Expires != 0 && now.Unix() >= c.Expires {
		return Claims{}, ErrInvalidToken
	}
	return c, nil
}
