package commerce_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

type noRefundProvider struct{ commerce.Provider }

func TestRefundBelowThresholdSkipsApproval(t *testing.T) {
	p := commercetest.NewProvider("fake", "s")
	policy := commerce.RefundPolicy{Threshold: commerce.IDR(100000), Approve: func(context.Context, commerce.RefundRequest) (commerce.RefundApproval, error) {
		t.Fatal("approver must not be called below the threshold")
		return commerce.RefundApproval{}, nil
	}}
	res, err := policy.Refund(context.Background(), p, commerce.RefundRequest{OrderID: "INV-1", Amount: commerce.IDR(100000)})
	if err != nil || res.Status != commerce.RefundSucceeded || res.Approval.Required {
		t.Fatalf("refund = %+v, %v", res, err)
	}
}

func TestRefundAboveThresholdNeedsApproval(t *testing.T) {
	p := commercetest.NewProvider("fake", "s")
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	approve, seen := true, -1
	policy := commerce.RefundPolicy{
		Threshold: commerce.IDR(100000),
		Now:       func() time.Time { return at },
		Approve: func(_ context.Context, req commerce.RefundRequest) (commerce.RefundApproval, error) {
			seen = len(p.Refunds())
			return commerce.RefundApproval{Approved: approve, Approver: "finance@example.com", Note: "damaged goods"}, nil
		},
	}
	req := commerce.RefundRequest{OrderID: "INV-1", Amount: commerce.IDR(100001)}
	res, err := policy.Refund(context.Background(), p, req)
	if err != nil {
		t.Fatal(err)
	}
	if seen != 0 || len(p.Refunds()) != 1 {
		t.Fatalf("provider must be called once, after approval (refunds at approval time: %d)", seen)
	}
	a := res.Approval
	if !a.Required || !a.Approved || a.Approver != "finance@example.com" || !a.DecidedAt.Equal(at) || a.Threshold != commerce.IDR(100000) {
		t.Fatalf("approval not recorded: %+v", a)
	}

	approve = false
	res, err = policy.Refund(context.Background(), p, req)
	if !errors.Is(err, commerce.ErrRefundNotApproved) || res.Status != commerce.RefundRejected || res.Approval.Approved {
		t.Fatalf("declined refund = %+v, %v", res, err)
	}
	if n := len(p.Refunds()); n != 1 {
		t.Fatalf("provider refunds = %d, want 1 (declined refund must not reach it)", n)
	}
}

func TestRefundFailsClosed(t *testing.T) {
	p := commercetest.NewProvider("fake", "s")
	ctx := context.Background()
	// Over threshold without an approver.
	if _, err := (commerce.RefundPolicy{Threshold: commerce.IDR(1)}).Refund(ctx, p, commerce.RefundRequest{OrderID: "o", Amount: commerce.IDR(2)}); err == nil {
		t.Error("missing approver must fail")
	}
	// A different currency than the threshold always needs approval.
	if _, err := (commerce.RefundPolicy{Threshold: commerce.IDR(1000)}).Refund(ctx, p, commerce.RefundRequest{OrderID: "o", Amount: commerce.NewAmount(1, "USD")}); err == nil {
		t.Error("cross-currency refund must need approval")
	}
	// Approval without a named approver is not an approval.
	anon := commerce.RefundPolicy{Approve: func(context.Context, commerce.RefundRequest) (commerce.RefundApproval, error) {
		return commerce.RefundApproval{Approved: true}, nil
	}}
	if _, err := anon.Refund(ctx, p, commerce.RefundRequest{OrderID: "o", Amount: commerce.IDR(1)}); !errors.Is(err, commerce.ErrRefundNotApproved) {
		t.Errorf("anonymous approval err = %v", err)
	}
	if _, err := (commerce.RefundPolicy{}).Refund(ctx, noRefundProvider{p}, commerce.RefundRequest{OrderID: "o", Amount: commerce.IDR(1)}); !errors.Is(err, commerce.ErrRefundUnsupported) {
		t.Errorf("non-refunder err = %v", err)
	}
	if len(p.Refunds()) != 0 {
		t.Error("no refund should have reached the provider")
	}
}
