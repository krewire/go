package commerce

import (
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// dokuNotificationHeaders are the headers DOKU sends with Checkout
// notifications (https://developers.doku.com/get-started-with-doku-api/notification/http-notification-sample-non-snap)
// and SNAP notifications (https://developers.doku.com/get-started-with-doku-api/notification/http-notification-sample-for-snap).
var dokuNotificationHeaders = []string{"Client-Id", "Request-Id", "Request-Timestamp", "Signature",
	"X-Timestamp", "X-Signature", "X-Partner-Id", "X-External-Id", "Channel-Id", "Authorization"}

// DOKUNotification is the envelope VerifyWebhook expects: DOKU signs the
// headers and the request path as well as the body, so the payload passed to
// Settle must carry them. Build it with ReadDOKUNotification.
type DOKUNotification struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Header map[string]string `json:"header"`
	Body   []byte            `json:"body"`
}

// ReadDOKUNotification reads a notification request (body capped at
// maxBytes, default 1 MiB) and returns the payload for VerifyWebhook/Settle.
func ReadDOKUNotification(r *http.Request, maxBytes int64) ([]byte, error) {
	n, err := readDOKUNotification(r, maxBytes)
	if err != nil {
		return nil, err
	}
	return json.Marshal(n)
}

func readDOKUNotification(r *http.Request, maxBytes int64) (DOKUNotification, error) {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return DOKUNotification{}, errs.UsageError("doku notification: read body failed")
	}
	if int64(len(body)) > maxBytes {
		return DOKUNotification{}, errs.UsageError("doku notification: body too large")
	}
	n := DOKUNotification{Method: r.Method, Path: r.URL.EscapedPath(), Header: map[string]string{}, Body: body}
	for _, h := range dokuNotificationHeaders {
		if v := r.Header.Get(h); v != "" {
			n.Header[h] = v
		}
	}
	return n, nil
}

// VerifyWebhook verifies a DOKUNotification envelope. Checkout notifications
// (Signature header) are checked with DOKUCheckoutSignature. SNAP
// notifications (Authorization bearer: virtual account, QRIS, direct debit)
// must carry a valid merchant-issued token (see SNAPTokenHandler); their
// X-SIGNATURE is checked only with SNAPVerifyNotificationSignature. All
// comparisons are constant-time; a missing or wrong credential is an error.
// The event's status is only a trigger: Settle confirms it with GetStatus.
// SignatureVerified is true only when a signature over the body matched.
func (p *DOKUProvider) VerifyWebhook(payload []byte) (*WebhookEvent, error) {
	var n DOKUNotification
	if err := json.Unmarshal(payload, &n); err != nil || n.Header == nil {
		return nil, errs.UsageError("doku notification: payload is not a DOKUNotification envelope (use ReadDOKUNotification)")
	}
	h := http.Header{}
	for k, v := range n.Header {
		h.Set(k, v)
	}
	var ev *WebhookEvent
	var err error
	switch {
	case h.Get("Signature") != "":
		ev, err = p.verifyCheckout(n, h)
	case h.Get("Authorization") != "" || h.Get("X-Signature") != "":
		ev, err = p.verifySNAP(n, h)
	default:
		return nil, errs.FailureError("doku notification: signature header missing")
	}
	if err != nil {
		return nil, err
	}
	ev.RawPayload = payload
	// One DOKU invoice is one payment: Settle keys idempotency by invoice, so
	// Checkout and SNAP notifications for the same payment deduplicate.
	ev.TransactionID = ""
	return ev, nil
}

func (p *DOKUProvider) verifyCheckout(n DOKUNotification, h http.Header) (*WebhookEvent, error) {
	if h.Get("Client-Id") != p.cfg.ClientID {
		return nil, errs.FailureError("doku notification: Client-Id does not match this merchant")
	}
	target := n.Path
	if p.cfg.NotificationPath != "" {
		target = p.cfg.NotificationPath
	}
	want := DOKUCheckoutSignature(p.cfg.SecretKey, p.cfg.ClientID, h.Get("Request-Id"), h.Get("Request-Timestamp"),
		http.MethodPost, target, n.Body)
	got := h.Get("Signature")
	if !hmac.Equal([]byte(got), []byte(want)) {
		return nil, errs.FailureError("doku notification: invalid signature")
	}
	var st dokuOrderStatus
	if err := json.Unmarshal(n.Body, &st); err != nil || st.Order.InvoiceNumber == "" {
		return nil, errs.UsageError("doku notification: body has no order.invoice_number")
	}
	amount, _ := st.amount() // unparsable: Settle relies on the status query's amount
	return &WebhookEvent{OrderID: st.Order.InvoiceNumber, StatusCode: st.Transaction.Status, Amount: amount,
		PaymentType: st.Channel.ID, TransactionStatus: st.status(), SignatureKey: redactSignature(got),
		SignatureVerified: true}, nil
}

// dokuSNAPNotification covers the virtual-account payment notification
// (trxId, paidAmount) and the direct-debit notify (originalPartnerReferenceNo,
// latestTransactionStatus, amount), from
// https://developers.doku.com/get-started-with-doku-api/notification/http-notification-sample-for-snap
type dokuSNAPNotification struct {
	TrxID                      string         `json:"trxId"`
	PaidAmount                 *dokuSNAPMoney `json:"paidAmount"`
	OriginalPartnerReferenceNo string         `json:"originalPartnerReferenceNo"`
	LatestTransactionStatus    string         `json:"latestTransactionStatus"`
	Amount                     *dokuSNAPMoney `json:"amount"`
	AdditionalInfo             struct {
		Channel   string `json:"channel"`
		ChannelID string `json:"channelId"`
	} `json:"additionalInfo"`
}

type dokuSNAPMoney struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

func (m *dokuSNAPMoney) amount() Amount {
	if m == nil || m.Value == "" {
		return Amount{}
	}
	a, err := ParseAmount(m.Value, currencyOrDefault(m.Currency), RoundExact)
	if err != nil {
		return Amount{}
	}
	return a
}

func (p *DOKUProvider) verifySNAP(n DOKUNotification, h http.Header) (*WebhookEvent, error) {
	bearer := strings.TrimSpace(strings.TrimPrefix(h.Get("Authorization"), "Bearer "))
	if err := p.VerifyMerchantToken(bearer); err != nil {
		return nil, errs.FailureError("doku snap notification: bearer is not a valid merchant-issued token")
	}
	ev := &WebhookEvent{}
	if p.cfg.SNAPVerifyNotificationSignature {
		token := bearer
		if p.cfg.SNAPNotificationToken == SNAPTokenOwn {
			p.tokens.mu.Lock()
			token = p.tokens.token
			p.tokens.mu.Unlock()
		}
		want, err := DOKUSNAPSymmetricSignature(p.snapSec, n.Method, n.Path, token, h.Get("X-Timestamp"), n.Body)
		if err != nil {
			return nil, err
		}
		got := h.Get("X-Signature")
		if got == "" || !hmac.Equal([]byte(got), []byte(want)) {
			return nil, errs.FailureError("doku snap notification: invalid signature")
		}
		ev.SignatureKey, ev.SignatureVerified = redactSignature(got), true
	}
	var b dokuSNAPNotification
	if err := json.Unmarshal(n.Body, &b); err != nil {
		return nil, errs.UsageError("doku snap notification: body is not JSON")
	}
	switch {
	case b.TrxID != "": // VA payment notification: sent when the VA is paid
		ev.OrderID, ev.Amount, ev.TransactionStatus = b.TrxID, b.PaidAmount.amount(), StatusSettled
		ev.PaymentType, ev.StatusCode = b.AdditionalInfo.Channel, "VA_PAID"
	case b.OriginalPartnerReferenceNo != "":
		// Direct debit / e-wallet notify (documented) and QRIS notify on
		// /v1.0/qr/qr-mpm-notify (path observed in a production integration;
		// its body fields are assumed to follow the same SNAP notify shape,
		// verify against provider docs). Settle confirms either way.
		ev.OrderID, ev.Amount = b.OriginalPartnerReferenceNo, b.Amount.amount()
		ev.TransactionStatus, ev.StatusCode = snapStatus(b.LatestTransactionStatus), b.LatestTransactionStatus
		ev.PaymentType = b.AdditionalInfo.ChannelID
		if ev.PaymentType == "" && strings.HasSuffix(n.Path, "/qr/qr-mpm-notify") {
			ev.PaymentType = "QRIS"
		}
	default:
		return nil, errs.UsageError("doku snap notification: no trxId or originalPartnerReferenceNo")
	}
	return ev, nil
}

// snapStatus maps latestTransactionStatus: 00 success, 01 initiated,
// 02 paying, 03 pending, 04 refunded, 05 canceled, 06 failed, 07 not found
// (https://developers.doku.com/get-started-with-doku-api/check-status-api/snap).
func snapStatus(code string) PaymentStatus {
	switch code {
	case "00":
		return StatusSettled
	case "04", "05":
		return StatusCancelled
	case "06":
		return StatusFailed
	default:
		return StatusPending
	}
}

// DOKUSNAPAck returns a minimal JSON body to answer a SNAP notification
// with: "2002500" VA, "2005200" QRIS, "2005600" direct debit. Prefer
// SNAPNotificationHandler, which also echoes virtualAccountData for VA as a
// production integration did. Checkout notifications need only an HTTP 2xx.
func DOKUSNAPAck(responseCode string) []byte {
	return []byte(fmt.Sprintf(`{"responseCode":%q,"responseMessage":"Successful"}`, responseCode))
}
