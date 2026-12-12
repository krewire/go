package landing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/krewire/krewire/web/qr"
)

// DraftStore returns the draft of a page for signed previews.
type DraftStore interface {
	Draft(ctx context.Context, tenant, slug string) (Page, error)
}

// PreviewParam is the query parameter that carries a preview token.
const PreviewParam = "preview"

// Preview token errors.
var (
	ErrPreviewInvalid = errors.New("landing: invalid preview token")
	ErrPreviewExpired = errors.New("landing: preview token expired")
)

// PreviewSigner issues and checks signed, expiring preview tokens for
// drafts. A token is bound to one tenant and slug.
type PreviewSigner struct {
	// Key is the HMAC-SHA256 key; at least 32 random bytes.
	Key []byte
	// TTL defaults to one hour.
	TTL time.Duration
	// Now defaults to time.Now.
	Now func() time.Time
}

func (s *PreviewSigner) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Token returns a preview token for the page and its expiry.
func (s *PreviewSigner) Token(tenant, slug string) (string, time.Time, error) {
	if len(s.Key) < 32 {
		return "", time.Time{}, errors.New("landing: preview key must be at least 32 bytes")
	}
	ttl := s.TTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	exp := s.now().Add(ttl).Truncate(time.Second)
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(exp.Unix()))
	enc := base64.RawURLEncoding
	return enc.EncodeToString(b[:]) + "." + enc.EncodeToString(s.mac(tenant, slug, b[:])), exp, nil
}

// Verify checks a token for the page.
func (s *PreviewSigner) Verify(token, tenant, slug string) error {
	if len(s.Key) < 32 {
		return ErrPreviewInvalid
	}
	expPart, sigPart, ok := strings.Cut(token, ".")
	enc := base64.RawURLEncoding
	exp, err1 := enc.DecodeString(expPart)
	sig, err2 := enc.DecodeString(sigPart)
	if !ok || err1 != nil || err2 != nil || len(exp) != 8 {
		return ErrPreviewInvalid
	}
	if !hmac.Equal(sig, s.mac(tenant, slug, exp)) {
		return ErrPreviewInvalid
	}
	if !s.now().Before(time.Unix(int64(binary.BigEndian.Uint64(exp)), 0)) {
		return ErrPreviewExpired
	}
	return nil
}

func (s *PreviewSigner) mac(tenant, slug string, exp []byte) []byte {
	m := hmac.New(sha256.New, s.Key)
	m.Write([]byte("krewire-landing-preview\x00" + tenant + "\x00" + slug + "\x00"))
	m.Write(exp)
	return m.Sum(nil)
}

// PreviewLink is a signed preview URL and its QR code for opening the draft
// on another device.
type PreviewLink struct {
	URL     string    `json:"url"`
	Expires time.Time `json:"expires"`
	// QR is the URL as a QR code SVG data: URI, generated locally so the
	// URL is never sent to a QR service.
	QR string `json:"qr"`
}

// Link builds the preview link of a page under base (the tenant's site
// origin, e.g. "https://shop.example").
func (s *PreviewSigner) Link(base, tenant, slug string) (PreviewLink, error) {
	tok, exp, err := s.Token(tenant, slug)
	if err != nil {
		return PreviewLink{}, err
	}
	path := "/" + slug
	if slug == IndexSlug {
		path = "/"
	}
	u := strings.TrimRight(base, "/") + path + "?" + PreviewParam + "=" + url.QueryEscape(tok)
	code, err := qr.Encode(u, qr.M)
	if err != nil {
		return PreviewLink{}, err
	}
	return PreviewLink{URL: u, Expires: exp, QR: code.DataURI(4)}, nil
}
