package commerce

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/krewire/krewire/errs"
)

// RefundStatus is the provider-reported state of a refund.
type RefundStatus string

const (
	RefundPending   RefundStatus = "pending"
	RefundSucceeded RefundStatus = "succeeded"
	RefundFailed    RefundStatus = "failed"
	// RefundRejected means the approval callback declined; the provider was not called.
	RefundRejected RefundStatus = "rejected"
)

// RefundRequest asks a provider to return money for a settled order.
type RefundRequest struct {
	OrderID       string `json:"order_id"`
	TransactionID string `json:"transaction_id,omitempty"`
	Amount        Amount `json:"amount"`
	Reason        string `json:"reason,omitempty"`
	// IdempotencyKey lets providers that support it deduplicate retries.
	IdempotencyKey string            `json:"idempotency_key,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

// RefundApproval records the approval step for a refund.
type RefundApproval struct {
	Required  bool      `json:"required"`
	Threshold Amount    `json:"threshold,omitzero"`
	Approved  bool      `json:"approved"`
	Approver  string    `json:"approver,omitempty"`
	Note      string    `json:"note,omitempty"`
	DecidedAt time.Time `json:"decided_at,omitzero"`
}

// RefundResponse is the result of a refund.
type RefundResponse struct {
	RefundID string       `json:"refund_id,omitempty"`
	OrderID  string       `json:"order_id"`
	Amount   Amount       `json:"amount"`
	Status   RefundStatus `json:"status"`
	// Approval is set by RefundPolicy.
	Approval *RefundApproval `json:"approval,omitempty"`
}

// Refunder is an optional Provider capability. Check for it with a type
// assertion; providers without refunds still satisfy Provider.
type Refunder interface {
	Refund(ctx context.Context, req RefundRequest) (*RefundResponse, error)
}

// ErrRefundUnsupported is returned when the provider does not implement Refunder.
var ErrRefundUnsupported = errors.New("commerce: provider does not support refunds")

// ErrRefundNotApproved is returned when a refund that needs approval is declined.
var ErrRefundNotApproved = errors.New("commerce: refund not approved")

// RefundApprover decides on a refund above the threshold. It must return a
// non-empty Approver when it approves.
type RefundApprover func(ctx context.Context, req RefundRequest) (RefundApproval, error)

// RefundPolicy guards refunds: any refund above Threshold (or in another
// currency than Threshold) must be approved by Approve before the provider is
// called. A zero Threshold requires approval for every refund.
type RefundPolicy struct {
	Threshold Amount
	Approve   RefundApprover
	// Now is used to stamp DecidedAt; defaults to time.Now.
	Now func() time.Time
}

// Refund applies the policy and then calls the provider's Refunder.
func (rp RefundPolicy) Refund(ctx context.Context, p Provider, req RefundRequest) (*RefundResponse, error) {
	r, ok := p.(Refunder)
	if !ok {
		return nil, ErrRefundUnsupported
	}
	if req.OrderID == "" {
		return nil, errs.UsageError("refund: order_id is required")
	}
	if err := req.Amount.Validate(); err != nil {
		return nil, err
	}
	if req.Amount.Minor <= 0 {
		return nil, errs.UsageError("refund: amount must be greater than zero")
	}
	approval := RefundApproval{Threshold: rp.Threshold}
	approval.Required = rp.Threshold.IsZero() || req.Amount.Currency != rp.Threshold.Currency ||
		req.Amount.Minor > rp.Threshold.Minor
	if approval.Required {
		if rp.Approve == nil {
			return nil, errs.UsageError("refund: amount exceeds threshold and no approver is configured")
		}
		got, err := rp.Approve(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("refund approval: %w", err)
		}
		now := time.Now
		if rp.Now != nil {
			now = rp.Now
		}
		approval.Approved, approval.Approver, approval.Note = got.Approved && got.Approver != "", got.Approver, got.Note
		approval.DecidedAt = got.DecidedAt
		if approval.DecidedAt.IsZero() {
			approval.DecidedAt = now()
		}
		if !approval.Approved {
			return &RefundResponse{OrderID: req.OrderID, Amount: req.Amount, Status: RefundRejected,
				Approval: &approval}, ErrRefundNotApproved
		}
	}
	res, err := r.Refund(ctx, req)
	if err != nil {
		return nil, err
	}
	res.Approval = &approval
	return res, nil
}
