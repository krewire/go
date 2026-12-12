package commerce_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

func submitted(t *testing.T, f *fixture, key string) commerce.Order {
	t.Helper()
	res, err := f.co.Submit(t.Context(), digitalRequest(key))
	if err != nil {
		t.Fatal(err)
	}
	return res.Order
}

func countPaid(o commerce.Order) int {
	n := 0
	for _, e := range o.History {
		if e.To == commerce.OrderPaid {
			n++
		}
	}
	return n
}

func TestSettleTwiceOnePaidTransition(t *testing.T) {
	f := newFixture(t)
	o := submitted(t, f, "k")
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	amount := o.Totals.CustomerTotal
	f.provider.SetStatus(o.InvoiceID, o.TransactionID, commerce.StatusSettled, amount)
	payload := f.provider.Notification(o.InvoiceID, o.TransactionID, commerce.StatusSettled, amount)

	d, res, err := f.svc.SettleWebhook(t.Context(), settler, f.provider, payload)
	if err != nil || d.Action != commerce.ActionSettle || !res.Applied || res.Order.Status != commerce.OrderPaid ||
		res.Order.PaidAt.IsZero() {
		t.Fatalf("first settle: %+v %+v %v", d, res, err)
	}
	before := len(res.Order.History)
	d, res, err = f.svc.SettleWebhook(t.Context(), settler, f.provider, payload)
	if err != nil || res.Applied || len(res.Order.History) != before || countPaid(res.Order) != 1 {
		t.Fatalf("second settle: %+v %+v %v", d, res, err)
	}
	// Replaying the decision itself is also idempotent.
	res, _ = f.svc.ApplySettlement(t.Context(), commerce.SettlementDecision{Action: commerce.ActionSettle,
		OrderID: o.InvoiceID})
	if res.Applied || countPaid(res.Order) != 1 {
		t.Errorf("replayed decision applied again: %+v", res)
	}
	paid := res.Order.History[len(res.Order.History)-1]
	if paid.Actor != "provider:fake" || paid.Data["transaction_id"] != o.TransactionID || paid.Reason == "" {
		t.Errorf("paid event lacks who/why: %+v", paid)
	}
}

func TestSettleConcurrent(t *testing.T) {
	f := newFixture(t)
	o := submitted(t, f, "k")
	amount := o.Totals.CustomerTotal
	f.provider.SetStatus(o.InvoiceID, o.TransactionID, commerce.StatusSettled, amount)
	payload := f.provider.Notification(o.InvoiceID, o.TransactionID, commerce.StatusSettled, amount)
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	var applied atomic.Int64
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			// Half the goroutines use their own processed store, so only the
			// atomic order update can keep the paid transition unique.
			s := settler
			if i%2 == 1 {
				s = commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
			}
			if _, res, err := f.svc.SettleWebhook(context.Background(), s, f.provider, payload); err == nil && res.Applied {
				applied.Add(1)
			}
		})
	}
	wg.Wait()
	got, _ := f.orders.Get(t.Context(), o.ID)
	if applied.Load() != 1 || countPaid(got) != 1 {
		t.Errorf("applied %d times, %d paid events", applied.Load(), countPaid(got))
	}
}

func TestReturnURLNeverChangesStatus(t *testing.T) {
	f := newFixture(t)
	o := submitted(t, f, "k")
	forged := url.Values{"status": {"success"}, "transaction_status": {"settlement"}, "paid": {"true"}}
	for range 3 {
		v, err := f.svc.Return(t.Context(), o.ID, forged)
		if err != nil || v.Paid || v.Mode != commerce.SuccessPending || v.WhatsAppURL != "" {
			t.Fatalf("return view before payment: %+v %v", v, err)
		}
	}
	got, _ := f.orders.Get(t.Context(), o.ID)
	if got.Status != commerce.OrderPendingPayment || got.Version != o.Version || len(got.History) != len(o.History) {
		t.Fatalf("return URL changed the order: %+v", got)
	}

	_, _ = f.svc.ApplySettlement(t.Context(), commerce.SettlementDecision{Action: commerce.ActionSettle,
		OrderID: o.InvoiceID, Reason: commerce.SettlementReason{Provider: "fake", Message: "confirmed"}})
	v, _ := f.svc.Return(t.Context(), o.ID, nil)
	if !v.Paid || v.Mode != commerce.SuccessWhatsApp || v.Headline != "Terima kasih Siti!" ||
		!strings.HasPrefix(v.WhatsAppURL, "https://wa.me/6281100001111?text=") ||
		!strings.Contains(waText(t, v.WhatsAppURL), "saya Siti Aminah, pesanan "+o.ID) {
		t.Errorf("success view %+v", v)
	}
}

func TestApplyStatusDecisions(t *testing.T) {
	f := newFixture(t)
	req := digitalRequest("k")
	req.Cart.CouponCodes = []string{"HEMAT"}
	res, err := f.co.Submit(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	o := res.Order
	r, _ := f.svc.ApplySettlement(t.Context(), commerce.SettlementDecision{Action: commerce.ActionRetryLater,
		OrderID: o.InvoiceID})
	if r.Applied || r.Order.Status != commerce.OrderPendingPayment {
		t.Fatalf("retry-later changed the order: %+v", r)
	}
	r, _ = f.svc.ApplySettlement(t.Context(), commerce.SettlementDecision{Action: commerce.ActionApplyStatus,
		Status: commerce.StatusExpired, OrderID: o.InvoiceID})
	if !r.Applied || r.Order.Status != commerce.OrderExpired {
		t.Fatalf("expire: %+v", r)
	}
	if st, _ := f.catalog.Coupons(t.Context(), []string{"HEMAT"}); st[0].Used != 0 {
		t.Errorf("coupon not released on expiry: %+v", st)
	}
	r, _ = f.svc.ApplySettlement(t.Context(), commerce.SettlementDecision{Action: commerce.ActionSettle,
		OrderID: o.InvoiceID})
	if !r.Applied || r.Order.Status != commerce.OrderPaid {
		t.Errorf("late confirmed payment must still settle: %+v", r)
	}
	if _, err := f.svc.ApplySettlement(t.Context(), commerce.SettlementDecision{OrderID: "nope"}); !errors.Is(err, commerce.ErrOrderNotFound) {
		t.Errorf("unknown invoice: %v", err)
	}
}

func TestFollowUpsAndUnpaid(t *testing.T) {
	f := newFixture(t)
	old := submitted(t, f, "old")
	*f.now = t0.Add(5 * time.Hour)
	_ = submitted(t, f, "new")
	if _, err := f.svc.LogFollowUp(t.Context(), old.ID, commerce.FollowUp{Actor: "merchant:1",
		Channel: commerce.FollowUpWhatsApp, Message: "Halo kak, pesanannya belum dibayar", Note: "first reminder"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.LogFollowUp(t.Context(), old.ID, commerce.FollowUp{Actor: "x", Channel: "pigeon"}); commerce.HTTPStatus(err) != 422 {
		t.Errorf("bad channel: %v", err)
	}
	c, err := f.svc.UnpaidOlderThan(t.Context(), 2*time.Hour)
	if err != nil || len(c) != 1 || c[0].OrderID != old.ID || c[0].FollowUps != 1 || c[0].Age != 5*time.Hour ||
		c[0].Phone != "+6281234567890" {
		t.Fatalf("candidates %+v %v", c, err)
	}
	got, _ := f.orders.Get(t.Context(), old.ID)
	if last := got.History[len(got.History)-1]; last.Type != commerce.EventFollowUp || last.Data["channel"] != "whatsapp" {
		t.Errorf("follow-up event %+v", last)
	}
}

func TestBulkTransitionNeedsApproval(t *testing.T) {
	f := newFixture(t)
	a, b := submitted(t, f, "a"), submitted(t, f, "b")
	_, _ = f.svc.ApplySettlement(t.Context(), commerce.SettlementDecision{Action: commerce.ActionSettle, OrderID: b.InvoiceID})
	ch := commerce.BulkChange{OrderIDs: []string{a.ID, b.ID, "missing"}, To: commerce.OrderCancelled,
		Reason: "unpaid for 48h", ProposedBy: "agent:followup"}
	unchanged := func() {
		t.Helper()
		if o, _ := f.orders.Get(t.Context(), a.ID); o.Status != commerce.OrderPendingPayment {
			t.Fatalf("changed without approval: %s", o.Status)
		}
	}
	res, err := f.svc.BulkTransition(t.Context(), ch, nil)
	if !errors.Is(err, commerce.ErrApprovalRequired) || len(res.Preview) != 3 || !res.Preview[0].Allowed ||
		res.Preview[1].Allowed || res.Preview[2].Allowed {
		t.Fatalf("no approver: %+v %v", res, err)
	}
	unchanged()
	decline := func(context.Context, commerce.BulkChange, []commerce.BulkPreview) (commerce.BulkApproval, error) {
		return commerce.BulkApproval{Approved: false, Approver: "owner"}, nil
	}
	if _, err := f.svc.BulkTransition(t.Context(), ch, decline); !errors.Is(err, commerce.ErrNotApproved) {
		t.Fatalf("declined: %v", err)
	}
	unchanged()
	anonymous := func(context.Context, commerce.BulkChange, []commerce.BulkPreview) (commerce.BulkApproval, error) {
		return commerce.BulkApproval{Approved: true}, nil
	}
	if _, err := f.svc.BulkTransition(t.Context(), ch, anonymous); !errors.Is(err, commerce.ErrNotApproved) {
		t.Fatalf("approval without approver: %v", err)
	}
	unchanged()
	approve := func(_ context.Context, _ commerce.BulkChange, p []commerce.BulkPreview) (commerce.BulkApproval, error) {
		return commerce.BulkApproval{Approved: true, Approver: "owner", Note: "ok"}, nil
	}
	res, err = f.svc.BulkTransition(t.Context(), ch, approve)
	if err != nil || len(res.Applied) != 1 || res.Applied[0] != a.ID {
		t.Fatalf("approved: %+v %v", res, err)
	}
	o, _ := f.orders.Get(t.Context(), a.ID)
	e := o.History[len(o.History)-1]
	if o.Status != commerce.OrderCancelled || e.Actor != "owner" || e.Data["proposed_by"] != "agent:followup" ||
		e.Reason != "unpaid for 48h" {
		t.Errorf("bulk event %+v", e)
	}
	if o, _ := f.orders.Get(t.Context(), b.ID); o.Status != commerce.OrderPaid {
		t.Errorf("paid order was cancelled: %s", o.Status)
	}
}

// waText decodes the prefilled text of a wa.me link.
func waText(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("text")
}
