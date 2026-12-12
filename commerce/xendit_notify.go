package commerce

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/krewire/krewire/errs"
)

// XenditCallbackTokenHeader carries the account's webhook verification
// token on every Xendit webhook (https://docs.xendit.co/docs/handling-webhooks).
const XenditCallbackTokenHeader = "x-callback-token"

// Session webhook events, from
// https://docs.xendit.co/apidocs/webhook-notification-sent-defined-webhook-url-updates-payment-session
const (
	XenditEventSessionCompleted = "payment_session.completed"
	XenditEventSessionExpired   = "payment_session.expired"
)

// XenditNotification is the envelope VerifyWebhook expects: the token is in
// a header, so the payload passed to Settle must carry it. Build it with
// ReadXenditNotification or NewXenditNotification.
type XenditNotification struct {
	CallbackToken string `json:"callback_token"`
	Body          []byte `json:"body"`
}

// NewXenditNotification returns the envelope for a callback token and body
// received by a non-net/http server.
func NewXenditNotification(callbackToken string, body []byte) []byte {
	b, _ := json.Marshal(XenditNotification{CallbackToken: callbackToken, Body: body})
	return b
}

// ReadXenditNotification reads a webhook request (body capped at maxBytes,
// default 1 MiB) and returns the payload for VerifyWebhook/Settle.
func ReadXenditNotification(r *http.Request, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return nil, errs.UsageError("xendit notification: read body failed")
	}
	if int64(len(body)) > maxBytes {
		return nil, errs.UsageError("xendit notification: body too large")
	}
	return NewXenditNotification(r.Header.Get(XenditCallbackTokenHeader), body), nil
}

type xenditSessionWebhook struct {
	Event string        `json:"event"`
	Data  xenditSession `json:"data"`
}

// VerifyWebhook verifies a XenditNotification envelope: the callback token
// must equal CallbackToken (compared in constant time over SHA-256 digests,
// so neither content nor length leaks). Only Payment Session events are
// accepted. The event carries no amount; Settle confirms status and amount
// with GetStatus. RawPayload holds the body only, never the token. It works
// in read-only mode.
func (p *XenditProvider) VerifyWebhook(payload []byte) (*WebhookEvent, error) {
	var n XenditNotification
	if err := json.Unmarshal(payload, &n); err != nil || n.Body == nil {
		return nil, errs.UsageError("xendit notification: payload is not a XenditNotification envelope (use ReadXenditNotification)")
	}
	if n.CallbackToken == "" {
		return nil, errs.FailureError("xendit notification: x-callback-token header missing")
	}
	got, want := sha256.Sum256([]byte(n.CallbackToken)), sha256.Sum256([]byte(p.cfg.CallbackToken))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		return nil, errs.FailureError("xendit notification: invalid x-callback-token")
	}
	var w xenditSessionWebhook
	if err := json.Unmarshal(n.Body, &w); err != nil {
		return nil, errs.UsageError("xendit notification: body is not JSON")
	}
	if w.Event != XenditEventSessionCompleted && w.Event != XenditEventSessionExpired {
		return nil, errs.UsageError(fmt.Sprintf("xendit notification: unsupported event %q", w.Event))
	}
	if w.Data.ReferenceID == "" || w.Data.PaymentSessionID == "" {
		return nil, errs.UsageError("xendit notification: data.reference_id or data.payment_session_id missing")
	}
	st, err := w.Data.status()
	if err != nil {
		return nil, err
	}
	return &WebhookEvent{OrderID: w.Data.ReferenceID, TransactionID: w.Data.PaymentSessionID, StatusCode: w.Data.Status,
		PaymentType: w.Event, TransactionStatus: st, SignatureVerified: true, RawPayload: n.Body}, nil
}
