// Package commercetest provides fakes for testing code built on
// github.com/krewire/krewire/commerce: an in-memory Provider and an httptest
// server that adapters point their API base URL at.
package commercetest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/krewire/krewire/commerce"
)

// Provider is a programmable, in-memory commerce.Provider. Notifications are
// JSON signed with HMAC-SHA256 over Secret; with an empty Secret they are
// accepted unsigned (SignatureVerified=false), which lets tests exercise
// unverified events. Real adapters reject notifications without a secret.
type Provider struct {
	ProviderName string
	Secret       string

	mu          sync.Mutex
	statuses    map[string]commerce.PaymentResponse
	statusErr   error
	statusCalls int
	refunds     []commerce.RefundRequest
}

// NewProvider returns a fake named name that signs notifications with secret.
func NewProvider(name, secret string) *Provider {
	return &Provider{ProviderName: name, Secret: secret}
}

type notification struct {
	OrderID       string                 `json:"order_id"`
	TransactionID string                 `json:"transaction_id"`
	Status        commerce.PaymentStatus `json:"status"`
	Amount        commerce.Amount        `json:"amount"`
	Signature     string                 `json:"signature"`
}

func (n notification) sign(secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%s|%s|%s|%d|%s", n.OrderID, n.TransactionID, n.Status, n.Amount.Minor, n.Amount.Currency)
	return hex.EncodeToString(mac.Sum(nil))
}

// Notification returns a signed notification payload.
func (p *Provider) Notification(orderID, txID string, st commerce.PaymentStatus, amount commerce.Amount) []byte {
	n := notification{OrderID: orderID, TransactionID: txID, Status: st, Amount: amount}
	n.Signature = n.sign(p.Secret)
	b, _ := json.Marshal(n)
	return b
}

// SetStatus sets what GetStatus reports for orderID.
func (p *Provider) SetStatus(orderID, txID string, st commerce.PaymentStatus, amount commerce.Amount) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.statuses == nil {
		p.statuses = make(map[string]commerce.PaymentResponse)
	}
	p.statuses[orderID] = commerce.PaymentResponse{OrderID: orderID, TransactionID: txID, Status: st, Amount: amount}
}

// FailStatus makes GetStatus return err (nil restores normal behaviour), for
// example to simulate a rate-limited or unavailable status API.
func (p *Provider) FailStatus(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.statusErr = err
}

// StatusCalls returns how many times GetStatus was called.
func (p *Provider) StatusCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.statusCalls
}

// Name implements commerce.Provider.
func (p *Provider) Name() string { return p.ProviderName }

// CreatePayment implements commerce.Provider and records a pending status.
func (p *Provider) CreatePayment(_ context.Context, req commerce.PaymentRequest) (*commerce.PaymentResponse, error) {
	amount, err := req.ResolveAmount(commerce.RoundExact)
	if err != nil {
		return nil, err
	}
	p.SetStatus(req.OrderID, "tx-"+req.OrderID, commerce.StatusPending, amount)
	return &commerce.PaymentResponse{OrderID: req.OrderID, TransactionID: "tx-" + req.OrderID,
		PaymentURL: "https://fake.invalid/pay/" + req.OrderID, Status: commerce.StatusPending, Amount: amount}, nil
}

// GetStatus implements commerce.Provider.
func (p *Provider) GetStatus(_ context.Context, orderID string) (*commerce.PaymentResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.statusCalls++
	if p.statusErr != nil {
		return nil, p.statusErr
	}
	st, ok := p.statuses[orderID]
	if !ok {
		return nil, fmt.Errorf("fake provider: unknown order %q", orderID)
	}
	return &st, nil
}

// VerifyWebhook implements commerce.Provider.
func (p *Provider) VerifyWebhook(payload []byte) (*commerce.WebhookEvent, error) {
	var n notification
	if err := json.Unmarshal(payload, &n); err != nil {
		return nil, err
	}
	verified := false
	if p.Secret != "" {
		if !hmac.Equal([]byte(n.Signature), []byte(n.sign(p.Secret))) {
			return nil, errors.New("fake provider: signature mismatch")
		}
		verified = true
	}
	return &commerce.WebhookEvent{OrderID: n.OrderID, TransactionID: n.TransactionID,
		TransactionStatus: n.Status, Amount: n.Amount, SignatureKey: n.Signature,
		SignatureVerified: verified, RawPayload: payload}, nil
}

// CancelPayment implements commerce.Provider.
func (p *Provider) CancelPayment(_ context.Context, orderID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	st, ok := p.statuses[orderID]
	if !ok {
		return fmt.Errorf("fake provider: unknown order %q", orderID)
	}
	st.Status = commerce.StatusCancelled
	p.statuses[orderID] = st
	return nil
}

// Refund implements commerce.Refunder and records the request.
func (p *Provider) Refund(_ context.Context, req commerce.RefundRequest) (*commerce.RefundResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refunds = append(p.refunds, req)
	return &commerce.RefundResponse{RefundID: fmt.Sprintf("rf-%d", len(p.refunds)), OrderID: req.OrderID,
		Amount: req.Amount, Status: commerce.RefundSucceeded}, nil
}

// Refunds returns the refund requests the provider received.
func (p *Provider) Refunds() []commerce.RefundRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]commerce.RefundRequest(nil), p.refunds...)
}
