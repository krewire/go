package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/krewire/krewire/errs"
)

const (
	xenditDocSession   = "https://docs.xendit.co/apidocs/get-session"
	xenditDocLifecycle = "https://docs.xendit.co/docs/payment-sessions-overview"

	// XenditSessionStatusObject is the Object of XenditStatusMap rows.
	XenditSessionStatusObject = "payment_session.status"
)

// XenditStatusMap maps every documented Payment Session status (the
// Payment_Session_SessionStatus enum of create/get-session and the session
// webhook) onto one PaymentStatus. Any other value is an *UnknownStatusError.
var XenditStatusMap = []StatusMapping{
	{Provider: ProviderXendit, Object: XenditSessionStatusObject, ProviderStatus: "ACTIVE", Status: StatusPending,
		DocURL: xenditDocSession, Note: "awaiting customer action; failed attempts may be retried in the same session"},
	{Provider: ProviderXendit, Object: XenditSessionStatusObject, ProviderStatus: "COMPLETED", Status: StatusSettled,
		DocURL: xenditDocSession, Note: "the session's payment succeeded (session_type PAY, capture_method AUTOMATIC)"},
	{Provider: ProviderXendit, Object: XenditSessionStatusObject, ProviderStatus: "EXPIRED", Status: StatusExpired,
		DocURL: xenditDocLifecycle, Note: "expires_at reached; cannot be reactivated"},
	{Provider: ProviderXendit, Object: XenditSessionStatusObject, ProviderStatus: "CANCELED", Status: StatusCancelled,
		DocURL: xenditDocLifecycle, Note: "cancelled through the cancel API; cannot be reactivated"},
}

// XenditRefundStatusMap maps the documented refund statuses
// (Payments_API_V3RefundStatus of https://docs.xendit.co/apidocs/create-a-refund)
// onto RefundStatus.
var XenditRefundStatusMap = map[string]RefundStatus{
	"SUCCEEDED": RefundSucceeded,
	"PENDING":   RefundPending,
	"FAILED":    RefundFailed,
}

// PaymentRequest.Metadata keys read by XenditProvider.
const (
	// XenditChannelsKey: comma-separated allowed_payment_channels for one
	// payment; must be a subset of XenditConfig.AllowedChannels when set.
	XenditChannelsKey = "xendit.allowed_payment_channels"
	// XenditCancelURLKey: cancel_return_url of the hosted page.
	XenditCancelURLKey = "xendit.cancel_return_url"
	// XenditDescriptionKey: session description (1-1000 characters).
	XenditDescriptionKey = "xendit.description"
	// XenditRefundReasonKey (RefundRequest.Metadata): FRAUDULENT, DUPLICATE,
	// REQUESTED_BY_CUSTOMER (default), CANCELLATION or OTHERS.
	XenditRefundReasonKey = "xendit.refund_reason"
)

var xenditRefundReasons = []string{"FRAUDULENT", "DUPLICATE", "REQUESTED_BY_CUSTOMER", "CANCELLATION", "OTHERS"}

// Wire format of POST /sessions (https://docs.xendit.co/apidocs/create-session).
type xenditSessionRequest struct {
	ReferenceID            string       `json:"reference_id"`
	SessionType            string       `json:"session_type"`
	Mode                   string       `json:"mode"`
	Amount                 json.Number  `json:"amount"`
	Currency               string       `json:"currency"`
	Country                string       `json:"country"`
	CaptureMethod          string       `json:"capture_method"`
	AllowedPaymentChannels []string     `json:"allowed_payment_channels,omitempty"`
	ExpiresAt              string       `json:"expires_at,omitempty"`
	Description            string       `json:"description,omitempty"`
	Items                  []xenditItem `json:"items,omitempty"`
	SuccessReturnURL       string       `json:"success_return_url,omitempty"`
	CancelReturnURL        string       `json:"cancel_return_url,omitempty"`
}

type xenditItem struct {
	ReferenceID   string      `json:"reference_id"`
	Type          string      `json:"type"`
	Name          string      `json:"name"`
	NetUnitAmount json.Number `json:"net_unit_amount"`
	Quantity      int         `json:"quantity"`
	Category      string      `json:"category"`
}

// xenditSession is the session object returned by create, get and cancel
// and sent as webhook data.
type xenditSession struct {
	PaymentSessionID string      `json:"payment_session_id"`
	ReferenceID      string      `json:"reference_id"`
	SessionType      string      `json:"session_type"`
	Status           string      `json:"status"`
	Amount           json.Number `json:"amount"`
	Currency         string      `json:"currency"`
	ExpiresAt        string      `json:"expires_at"`
	PaymentLinkURL   string      `json:"payment_link_url"`
	PaymentID        string      `json:"payment_id"`
}

func (s xenditSession) status() (PaymentStatus, error) {
	if s.SessionType != "" && s.SessionType != "PAY" {
		return "", errs.FailureError(fmt.Sprintf("xendit: session_type %q is not PAY", s.SessionType))
	}
	return MapProviderStatus(XenditStatusMap, ProviderXendit, XenditSessionStatusObject, s.Status)
}

func (s xenditSession) amount() (Amount, error) {
	if s.Amount == "" {
		return Amount{}, nil
	}
	return ParseAmount(s.Amount.String(), currencyOrDefault(s.Currency), RoundExact)
}

func (s xenditSession) response() (*PaymentResponse, error) {
	st, err := s.status()
	if err != nil {
		return nil, err
	}
	amount, err := s.amount()
	if err != nil {
		return nil, errs.FailureError("xendit: session amount is not exact in its currency")
	}
	out := &PaymentResponse{OrderID: s.ReferenceID, TransactionID: s.PaymentSessionID, PaymentURL: s.PaymentLinkURL,
		Status: st, Amount: amount}
	if t, err := time.Parse(time.RFC3339, s.ExpiresAt); err == nil {
		out.ExpiryTime = t
	}
	return out, nil
}

// CreatePayment creates a PAY session in PAYMENT_LINK mode with
// reference_id = req.OrderID and returns the hosted payment_link_url.
// PaymentResponse.OrderID stays the merchant's reference_id; TransactionID is
// the payment_session_id.
//
// Xendit documents no idempotency header for sessions, so the adapter
// deduplicates through XenditConfig.Sessions: an ACTIVE or COMPLETED session
// of the same amount is returned again, and an ACTIVE session of another
// amount is cancelled before a new one is created.
func (p *XenditProvider) CreatePayment(ctx context.Context, req PaymentRequest) (*PaymentResponse, error) {
	if p.cfg.ReadOnly {
		return nil, fmt.Errorf("xendit create payment: %w", ErrProviderReadOnly)
	}
	ref := strings.TrimSpace(req.OrderID)
	if ref == "" || len(ref) > xenditReferenceMax {
		return nil, errs.UsageError("xendit: order_id (reference_id) must be 1-64 characters")
	}
	amount, err := req.ResolveAmount(RoundExact)
	if err != nil {
		return nil, err
	}
	if !containsString(xenditCurrencies, string(amount.Currency)) {
		return nil, errs.UsageError(fmt.Sprintf("xendit: currency %s is not supported by sessions", amount.Currency))
	}
	if amount.Minor <= 0 {
		return nil, errs.UsageError("xendit: amount must be greater than zero")
	}
	channels, err := p.channels(req)
	if err != nil {
		return nil, err
	}
	if prev, err := p.reusable(ctx, ref, amount); prev != nil || err != nil {
		return prev, err
	}
	body := xenditSessionRequest{ReferenceID: ref, SessionType: "PAY", Mode: "PAYMENT_LINK",
		Amount: json.Number(amount.Decimal()), Currency: string(amount.Currency), Country: p.cfg.Country,
		CaptureMethod: "AUTOMATIC", AllowedPaymentChannels: channels, SuccessReturnURL: req.CallbackURL,
		CancelReturnURL: req.Metadata[XenditCancelURLKey], Description: req.Metadata[XenditDescriptionKey]}
	if p.cfg.SessionTTL > 0 {
		body.ExpiresAt = p.cfg.Now().Add(p.cfg.SessionTTL).UTC().Format(time.RFC3339)
	}
	for _, it := range req.Items {
		price, err := it.ResolveUnitPrice(amount.Currency, RoundExact)
		if err != nil {
			return nil, err
		}
		if it.ID == "" || it.Name == "" || it.Quantity < 1 || price.Currency != amount.Currency || price.Minor < 0 {
			return nil, errs.UsageError(fmt.Sprintf("xendit: item %q needs an id, a name, a quantity of at least 1 and a %s price",
				it.ID, amount.Currency))
		}
		cat := it.Category
		if cat == "" {
			cat = p.cfg.ItemCategory
		}
		body.Items = append(body.Items, xenditItem{ReferenceID: it.ID, Type: p.cfg.ItemType, Name: it.Name,
			NetUnitAmount: json.Number(price.Decimal()), Quantity: it.Quantity, Category: cat})
	}
	var s xenditSession
	if err := p.call(ctx, "create session", http.MethodPost, xenditSessionsPath, body, nil, &s); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(s.PaymentSessionID, xenditSessionPrefix) || s.PaymentLinkURL == "" {
		return nil, errs.FailureError("xendit create session: response has no payment_session_id or payment_link_url")
	}
	if s.ReferenceID != ref {
		return nil, errs.FailureError("xendit create session: response is for another reference_id")
	}
	if err := p.cfg.Sessions.AddSession(ctx, ref, s.PaymentSessionID); err != nil {
		// An unrecorded session could be paid but never confirmed: cancel it.
		_ = p.cancelSession(ctx, s.PaymentSessionID)
		return nil, fmt.Errorf("xendit create session: session store: %w", err)
	}
	// Test-mode links are on checkout-staging.xendit.co or dev.xen.to (the
	// payment_link_url example of create-session).
	if u, err := url.Parse(s.PaymentLinkURL); err == nil && p.cfg.Environment == XenditLive &&
		(strings.Contains(u.Host, "staging") || u.Host == "dev.xen.to") {
		return nil, errs.FailureError("xendit create session: live environment received a test-mode payment link")
	}
	out, err := s.response()
	if err != nil {
		return nil, err
	}
	if out.Amount.IsZero() {
		out.Amount = amount
	}
	return out, nil
}

// reusable returns the response to give for an existing session of ref, or
// nil when a new session must be created.
func (p *XenditProvider) reusable(ctx context.Context, ref string, amount Amount) (*PaymentResponse, error) {
	s, err := p.find(ctx, ref)
	if errors.Is(err, ErrXenditSessionUnknown) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	res, err := s.response()
	if err != nil {
		return nil, err
	}
	switch {
	case res.Status == StatusSettled && res.Amount != amount:
		return nil, errs.UsageError("xendit: this order_id was already paid with another amount")
	case res.Status == StatusSettled, res.Status == StatusPending && res.Amount == amount:
		return res, nil
	case res.Status == StatusPending:
		return nil, p.cancelSession(ctx, s.PaymentSessionID)
	}
	return nil, nil // expired or cancelled
}

// channels resolves allowed_payment_channels: XenditChannelsKey, else
// MethodChannels for req.Method, else AllowedChannels.
func (p *XenditProvider) channels(req PaymentRequest) ([]string, error) {
	var want []string
	if list := req.Metadata[XenditChannelsKey]; list != "" {
		want = strings.Split(list, ",")
	} else if req.Method != "" {
		if want = p.cfg.MethodChannels[req.Method]; len(want) == 0 {
			return nil, fmt.Errorf("xendit payment method %q has no MethodChannels: %w", req.Method, ErrChannelNotEnabled)
		}
	} else {
		return p.cfg.AllowedChannels, nil
	}
	var out []string
	for _, ch := range want {
		ch = strings.ToUpper(strings.TrimSpace(ch))
		if ch == "" || len(p.cfg.AllowedChannels) > 0 && !containsString(p.cfg.AllowedChannels, ch) {
			return nil, fmt.Errorf("xendit channel %q: %w", ch, ErrChannelNotEnabled)
		}
		out = append(out, ch)
	}
	return out, nil
}

func isXenditSessionID(id string) bool {
	return strings.HasPrefix(id, xenditSessionPrefix) && len(id) == xenditSessionIDLen
}

func xenditSessionPath(sessionID string) string {
	return xenditSessionsPath + "/" + url.PathEscape(sessionID)
}

// session reads one session and checks that it is the one asked for.
func (p *XenditProvider) session(ctx context.Context, sessionID string) (xenditSession, error) {
	var s xenditSession
	err := p.call(ctx, "get session", http.MethodGet, xenditSessionPath(sessionID), nil, nil, &s)
	if err == nil && s.PaymentSessionID != sessionID {
		err = errs.FailureError("xendit get session: response is for another session")
	}
	return s, err
}

// find resolves a reference_id (or a payment_session_id) to a session. With
// several sessions for one reference, a COMPLETED one wins, so a payment made
// on an older link is not missed; otherwise the newest is returned. If any
// session could not be read and none is COMPLETED, the error is returned.
func (p *XenditProvider) find(ctx context.Context, id string) (xenditSession, error) {
	if strings.TrimSpace(id) == "" {
		return xenditSession{}, errs.UsageError("order_id is required")
	}
	if isXenditSessionID(id) {
		return p.session(ctx, id)
	}
	ids, err := p.cfg.Sessions.Sessions(ctx, id)
	if err != nil {
		return xenditSession{}, fmt.Errorf("xendit session store: %w", err)
	}
	if len(ids) == 0 {
		return xenditSession{}, ErrXenditSessionUnknown
	}
	var newest xenditSession
	var firstErr error
	for i := len(ids) - 1; i >= 0; i-- {
		s, err := p.session(ctx, ids[i])
		if err == nil && s.ReferenceID != id {
			err = errs.FailureError("xendit get session: session belongs to another reference_id")
		}
		st, stErr := s.status()
		if err == nil {
			err = stErr
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if st == StatusSettled {
			return s, nil
		}
		if newest.PaymentSessionID == "" {
			newest = s
		}
	}
	return newest, firstErr
}

// GetStatus queries GET /sessions/{session_id} for the sessions recorded for
// orderID (the reference_id; a payment_session_id is accepted too). An
// undocumented status is an *UnknownStatusError, so Settle retries instead of
// settling. It works in read-only mode.
func (p *XenditProvider) GetStatus(ctx context.Context, orderID string) (*PaymentResponse, error) {
	s, err := p.find(ctx, orderID)
	var out *PaymentResponse
	if err == nil {
		out, err = s.response()
	}
	p.recordStatus(err)
	return out, err
}

// CancelPayment cancels the order's ACTIVE session with POST
// /sessions/{session_id}/cancel. Xendit answers 422 INVALID_SESSION_STATUS
// for sessions that are no longer ACTIVE.
func (p *XenditProvider) CancelPayment(ctx context.Context, orderID string) error {
	s, err := p.find(ctx, orderID)
	if err != nil {
		return err
	}
	return p.cancelSession(ctx, s.PaymentSessionID)
}

func (p *XenditProvider) cancelSession(ctx context.Context, sessionID string) error {
	return p.call(ctx, "cancel session", http.MethodPost, xenditSessionPath(sessionID)+"/cancel", nil, nil, nil)
}

type xenditRefundRequest struct {
	ReferenceID string      `json:"reference_id"`
	PaymentID   string      `json:"payment_id"`
	Amount      json.Number `json:"amount,omitempty"`
	Reason      string      `json:"reason"`
}

type xenditRefund struct {
	RefundID string      `json:"refund_id"`
	Status   string      `json:"status"`
	Amount   json.Number `json:"amount"`
	Currency string      `json:"currency"`
}

// Refund refunds a completed session's payment with POST /v3/refunds. The
// payment_id is read from the order's COMPLETED session; req.TransactionID
// may name that payment_session_id, or a payment_id directly.
// req.IdempotencyKey is required and becomes the refund reference_id. Xendit
// supports refunds for eligible card, e-wallet, direct debit and QR payments;
// other channels fail with an error matching ErrRefundUnsupported.
func (p *XenditProvider) Refund(ctx context.Context, req RefundRequest) (*RefundResponse, error) {
	if strings.TrimSpace(req.IdempotencyKey) == "" || len(req.IdempotencyKey) > 255 {
		return nil, errs.UsageError("xendit refund: idempotency_key (refund reference_id) must be 1-255 characters")
	}
	if err := req.Amount.Validate(); err != nil {
		return nil, err
	}
	if req.Amount.Minor <= 0 {
		return nil, errs.UsageError("xendit refund: amount must be greater than zero")
	}
	reason := req.Metadata[XenditRefundReasonKey]
	if reason == "" {
		reason = "REQUESTED_BY_CUSTOMER"
	}
	if !containsString(xenditRefundReasons, reason) {
		return nil, errs.UsageError(fmt.Sprintf("xendit refund: reason must be one of %s", strings.Join(xenditRefundReasons, ", ")))
	}
	paymentID := req.TransactionID
	if paymentID == "" || isXenditSessionID(paymentID) {
		id := paymentID
		if id == "" {
			id = req.OrderID
		}
		s, err := p.find(ctx, id)
		if err != nil {
			return nil, err
		}
		if st, err := s.status(); err != nil || st != StatusSettled || s.PaymentID == "" {
			return nil, errs.UsageError("xendit refund: session is not COMPLETED with a payment_id")
		}
		if a, err := s.amount(); err == nil && !a.IsZero() && a.Currency != req.Amount.Currency {
			return nil, errs.UsageError("xendit refund: currency differs from the payment's currency")
		}
		paymentID = s.PaymentID
	}
	body := xenditRefundRequest{ReferenceID: req.IdempotencyKey, PaymentID: paymentID,
		Amount: json.Number(req.Amount.Decimal()), Reason: reason}
	var r xenditRefund
	if err := p.call(ctx, "refund", http.MethodPost, xenditRefundsPath, body,
		map[string]string{"api-version": p.cfg.RefundAPIVersion}, &r); err != nil {
		return nil, err
	}
	st, ok := XenditRefundStatusMap[r.Status]
	if !ok {
		return nil, &UnknownStatusError{Provider: ProviderXendit, Object: "refund.status", ProviderStatus: r.Status}
	}
	out := &RefundResponse{RefundID: r.RefundID, OrderID: req.OrderID, Amount: req.Amount, Status: st}
	if r.Amount != "" {
		a, err := ParseAmount(r.Amount.String(), Currency(r.Currency), RoundExact)
		if r.Currency == "" {
			a, err = ParseAmount(r.Amount.String(), req.Amount.Currency, RoundExact)
		}
		if err != nil {
			return nil, errs.FailureError("xendit refund: refund amount is not exact in its currency")
		}
		out.Amount = a
	}
	return out, nil
}
