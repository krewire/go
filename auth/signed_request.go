package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Signed request headers.
const (
	HeaderSignTimestamp = "X-Krewire-Timestamp"
	HeaderSignNonce     = "X-Krewire-Nonce"
	HeaderSignPurpose   = "X-Krewire-Purpose"
	HeaderSignature     = "X-Krewire-Signature"

	// DefaultMaxSkew is the accepted clock difference between services.
	DefaultMaxSkew = 2 * time.Minute
	// DefaultMaxSignedBody bounds the body SignedRequests buffers.
	DefaultMaxSignedBody = 1 << 20

	requestDomain = "krewire.request.v1\n"
)

// RequestSigning configures service-to-service request signatures over
// method, path and query, timestamp, nonce, purpose and the raw body.
type RequestSigning struct {
	Keys    KeySet
	MaxSkew time.Duration // default DefaultMaxSkew
	Replay  ReplayStore   // required to verify: nonces are single-use
	Now     func() time.Time
}

func (c RequestSigning) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c RequestSigning) skew() time.Duration {
	if c.MaxSkew > 0 {
		return c.MaxSkew
	}
	return DefaultMaxSkew
}

func canonicalRequest(r *http.Request, ts, nonce, purpose string, body []byte) string {
	sum := sha256.Sum256(body)
	target := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	return r.Method + "\n" + target + "\n" + ts + "\n" + nonce + "\n" + purpose + "\n" + hex.EncodeToString(sum[:])
}

// SignRequest sets the signature headers on r for purpose and body. body must
// be exactly the bytes sent as the request body.
func SignRequest(r *http.Request, body []byte, purpose string, cfg RequestSigning) error {
	if !cfg.Keys.configured() {
		return ErrNotConfigured
	}
	if purpose == "" {
		return errors.New("auth: signed request requires a purpose")
	}
	nonce, err := randomID()
	if err != nil {
		return err
	}
	ts := strconv.FormatInt(cfg.now().Unix(), 10)
	sig := mac(cfg.Keys.Current, requestDomain, canonicalRequest(r, ts, nonce, purpose, body))
	r.Header.Set(HeaderSignTimestamp, ts)
	r.Header.Set(HeaderSignNonce, nonce)
	r.Header.Set(HeaderSignPurpose, purpose)
	r.Header.Set(HeaderSignature, base64.RawURLEncoding.EncodeToString(sig))
	return nil
}

// VerifyRequest checks r's signature for purpose over body, rejecting
// timestamps outside the allowed skew and replayed nonces. A request that
// fails an earlier check does not consume its nonce. Errors are *VerifyError.
func VerifyRequest(r *http.Request, body []byte, purpose string, cfg RequestSigning) error {
	if !cfg.Keys.configured() || cfg.Replay == nil || purpose == "" {
		return ErrNotConfigured
	}
	ts, nonce := r.Header.Get(HeaderSignTimestamp), r.Header.Get(HeaderSignNonce)
	sig, err := base64.RawURLEncoding.DecodeString(r.Header.Get(HeaderSignature))
	if err != nil || len(sig) == 0 || ts == "" || nonce == "" {
		return ErrMalformed
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return ErrMalformed
	}
	now := cfg.now()
	// The signature covers the purpose the receiver expects. The purpose
	// header is untrusted: it only selects the clearer reason, and only
	// when it carries a valid signature for that other purpose.
	if !cfg.Keys.verifyMAC(now, requestDomain, canonicalRequest(r, ts, nonce, purpose, body), sig) {
		if got := r.Header.Get(HeaderSignPurpose); got != "" && got != purpose &&
			cfg.Keys.verifyMAC(now, requestDomain, canonicalRequest(r, ts, nonce, got, body), sig) {
			return ErrWrongPurpose
		}
		return ErrBadSignature
	}
	signedAt := time.Unix(unix, 0)
	if d := now.Sub(signedAt); d > cfg.skew() || d < -cfg.skew() {
		return ErrStaleTimestamp
	}
	if cfg.Replay.Seen("req:"+nonce, signedAt.Add(cfg.skew())) {
		return ErrReplayed
	}
	return nil
}

// SignedRequestOptions configures RequireSignedRequest.
type SignedRequestOptions struct {
	MaxBody int64 // default DefaultMaxSignedBody
	// OnFailure observes every rejection (audit logging). It receives only
	// the request and the reason, never secrets or the body.
	OnFailure func(r *http.Request, reason Reason)
}

// RequireSignedRequest returns middleware that buffers the body (up to
// MaxBody), verifies the signature for purpose before the handler runs, and
// hands the handler a fresh reader over the verified bytes. Failures answer
// 401 (503 when not configured) with a JSON body naming only the reason.
func RequireSignedRequest(purpose string, cfg RequestSigning, opts ...SignedRequestOptions) Middleware {
	var o SignedRequestOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	if o.MaxBody <= 0 {
		o.MaxBody = DefaultMaxSignedBody
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body []byte
			if r.Body != nil {
				b, err := io.ReadAll(io.LimitReader(r.Body, o.MaxBody+1))
				_ = r.Body.Close()
				if err != nil || int64(len(b)) > o.MaxBody {
					writeSignedFailure(w, r, o, ReasonBodyTooLarge, http.StatusRequestEntityTooLarge)
					return
				}
				body = b
			}
			if err := VerifyRequest(r, body, purpose, cfg); err != nil {
				reason, status := FailureReason(err), http.StatusUnauthorized
				if reason == ReasonNotConfigured {
					status = http.StatusServiceUnavailable
				}
				writeSignedFailure(w, r, o, reason, status)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
			next.ServeHTTP(w, r)
		})
	}
}

func writeSignedFailure(w http.ResponseWriter, r *http.Request, o SignedRequestOptions, reason Reason, status int) {
	if o.OnFailure != nil {
		o.OnFailure(r, reason)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": "signature_rejected", "reason": string(reason)})
}
