package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"time"
)

// Reason classifies a handoff or signed-request verification failure. It is
// safe for agents and audit logs: it never carries secrets or token contents.
type Reason string

// Verification failure reasons.
const (
	ReasonNotConfigured  Reason = "not_configured"
	ReasonMalformed      Reason = "malformed"
	ReasonBadSignature   Reason = "bad_signature"
	ReasonExpired        Reason = "expired"
	ReasonWrongAudience  Reason = "wrong_audience"
	ReasonWrongPurpose   Reason = "wrong_purpose"
	ReasonReplayed       Reason = "replayed"
	ReasonStaleTimestamp Reason = "stale_timestamp"
	ReasonBodyTooLarge   Reason = "body_too_large"
)

// VerifyError is a structured verification failure. Compare with errors.Is
// against the Err* sentinels or read Reason through errors.As.
type VerifyError struct {
	Reason Reason
}

func (e *VerifyError) Error() string { return "auth: verification failed: " + string(e.Reason) }

// Verification sentinels, one per Reason.
var (
	ErrNotConfigured  = &VerifyError{ReasonNotConfigured}
	ErrMalformed      = &VerifyError{ReasonMalformed}
	ErrBadSignature   = &VerifyError{ReasonBadSignature}
	ErrExpired        = &VerifyError{ReasonExpired}
	ErrWrongAudience  = &VerifyError{ReasonWrongAudience}
	ErrWrongPurpose   = &VerifyError{ReasonWrongPurpose}
	ErrReplayed       = &VerifyError{ReasonReplayed}
	ErrStaleTimestamp = &VerifyError{ReasonStaleTimestamp}
)

// FailureReason returns the Reason carried by err, or "" when err is not a
// verification failure.
func FailureReason(err error) Reason {
	var ve *VerifyError
	if errors.As(err, &ve) {
		return ve.Reason
	}
	return ""
}

// MinSigningSecretLength is the minimum HMAC secret length in bytes. Shorter
// secrets are treated as not configured.
const MinSigningSecretLength = 32

// KeySet holds the shared HMAC secret and, during a rotation, the previous
// one. Signing always uses Current. Previous verifies only while the clock is
// before PreviousUntil; a zero PreviousUntil never accepts it.
type KeySet struct {
	Current       []byte
	Previous      []byte
	PreviousUntil time.Time
}

// configured reports whether the key set can sign and verify.
func (k KeySet) configured() bool { return len(k.Current) >= MinSigningSecretLength }

// mac returns HMAC-SHA256(key, domain || msg). The domain separates handoff
// tokens from signed requests so one can never stand in for the other.
func mac(key []byte, domain, msg string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(domain))
	h.Write([]byte(msg))
	return h.Sum(nil)
}

// verifyMAC checks sig against the current key and, inside the rotation
// window, the previous key. Every comparison is constant time (hmac.Equal)
// and both candidates are always computed so timing does not reveal which
// key matched.
func (k KeySet) verifyMAC(now time.Time, domain, msg string, sig []byte) bool {
	ok := hmac.Equal(sig, mac(k.Current, domain, msg))
	prevOK := false
	if len(k.Previous) >= MinSigningSecretLength {
		prevOK = hmac.Equal(sig, mac(k.Previous, domain, msg)) && now.Before(k.PreviousUntil)
	}
	return ok || prevOK
}
