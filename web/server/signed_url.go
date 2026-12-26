package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	signedURLExpiresParam   = "expires"
	signedURLSignatureParam = "signature"
)

// SignedURL signs rawURL with an HMAC-SHA256 signature query parameter.
func SignedURL(rawURL, secret string) (string, error) {
	return signURLWithExpiry(rawURL, secret, time.Time{})
}

// TemporarySignedURL signs rawURL with an expiration timestamp and HMAC-SHA256 signature.
func TemporarySignedURL(rawURL, secret string, expiresAt time.Time) (string, error) {
	if expiresAt.IsZero() {
		return "", errors.New("web: TemporarySignedURL requires a non-zero expiration time")
	}
	return signURLWithExpiry(rawURL, secret, expiresAt)
}

func signURLWithExpiry(rawURL, secret string, expiresAt time.Time) (string, error) {
	if strings.TrimSpace(secret) == "" {
		return "", errors.New("web: signed URL secret is required")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Del(signedURLSignatureParam)
	if !expiresAt.IsZero() {
		q.Set(signedURLExpiresParam, strconv.FormatInt(expiresAt.Unix(), 10))
	} else {
		q.Del(signedURLExpiresParam)
	}
	u.RawQuery = q.Encode()
	sig := computeURLSignature(u.String(), secret)
	q.Set(signedURLSignatureParam, sig)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func computeURLSignature(canonicalURL, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonicalURL))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySignedURL validates the HMAC-SHA256 signature and optional expiration
// timestamp on r. It returns false when missing, tampered, or expired.
func VerifySignedURL(r *http.Request, secret string, now ...time.Time) bool {
	if r == nil || strings.TrimSpace(secret) == "" {
		return false
	}
	q := r.URL.Query()
	gotSig := strings.TrimSpace(q.Get(signedURLSignatureParam))
	if gotSig == "" {
		return false
	}
	if expRaw := strings.TrimSpace(q.Get(signedURLExpiresParam)); expRaw != "" {
		expUnix, err := strconv.ParseInt(expRaw, 10, 64)
		if err != nil {
			return false
		}
		ref := time.Now()
		if len(now) > 0 && !now[0].IsZero() {
			ref = now[0]
		}
		if ref.Unix() > expUnix {
			return false
		}
	}
	scheme := SchemeFrom(r.Context())
	if scheme == "" {
		if r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	q.Del(signedURLSignatureParam)
	canonical := url.URL{
		Scheme:   scheme,
		Host:     r.Host,
		Path:     r.URL.Path,
		RawQuery: q.Encode(),
	}
	if want := computeURLSignature(canonical.String(), secret); constantTimeEqual(gotSig, want) {
		return true
	}
	// Also support relative signed URLs generated without scheme/host.
	rel := url.URL{
		Path:     r.URL.Path,
		RawQuery: q.Encode(),
	}
	return constantTimeEqual(gotSig, computeURLSignature(rel.String(), secret))
}

// RequireSignedURL rejects requests without a valid, unexpired URL signature
// with 403 Forbidden.
func RequireSignedURL(secret string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !VerifySignedURL(r, secret) {
				ErrorFor(w, r, Forbidden("invalid or expired signature"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
