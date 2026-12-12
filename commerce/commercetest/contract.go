package commercetest

import (
	"context"
	"testing"

	"github.com/krewire/krewire/commerce"
)

// ContractSubject adapts one provider adapter, wired to a fake API, to the
// shared contract suite. Statuses are given as commerce.PaymentStatus; the
// subject translates them into the provider's own vocabulary.
type ContractSubject struct {
	Provider commerce.Provider
	// SetStatus makes the fake API report st for the provider-facing ID that
	// CreatePayment returned (PaymentResponse.OrderID).
	SetStatus func(t *testing.T, invoiceID string, st commerce.PaymentStatus)
	// Notification returns a correctly signed notification payload, in the
	// form the adapter's VerifyWebhook expects, reporting st and amount.
	Notification func(t *testing.T, invoiceID string, st commerce.PaymentStatus, amount commerce.Amount) []byte
	// Forged returns the same notification with a missing or wrong signature.
	Forged func(t *testing.T, invoiceID string, st commerce.PaymentStatus, amount commerce.Amount) []byte
	// FailStatus makes the next status query for invoiceID fail (for
	// example with HTTP 503).
	FailStatus func(t *testing.T, invoiceID string)
}

// contractStatuses are the statuses every adapter must report and map.
var contractStatuses = []commerce.PaymentStatus{commerce.StatusPending, commerce.StatusSettled,
	commerce.StatusExpired, commerce.StatusCancelled}

// RunProviderContract runs the provider-neutral contract every payment
// adapter must pass: create, status mapping, notification verification and
// status-confirmed, idempotent settlement. newSubject is called once per
// subtest so state does not leak between them.
func RunProviderContract(t *testing.T, newSubject func(t *testing.T) *ContractSubject) {
	ctx := context.Background()
	amount := commerce.IDR(150000)
	create := func(t *testing.T, s *ContractSubject, order string) string {
		t.Helper()
		res, err := s.Provider.CreatePayment(ctx, commerce.PaymentRequest{OrderID: order, Amount: amount,
			Customer: commerce.CustomerDetail{FirstName: "Budi", Email: "budi@example.com"}})
		if err != nil {
			t.Fatalf("CreatePayment: %v", err)
		}
		if res.OrderID == "" || res.PaymentURL == "" || res.Status != commerce.StatusPending {
			t.Fatalf("CreatePayment = %+v: want an invoice ID, a payment URL and pending", res)
		}
		if !res.Amount.IsZero() && res.Amount != amount {
			t.Fatalf("CreatePayment amount = %s, want %s", res.Amount, amount)
		}
		return res.OrderID
	}

	t.Run("name", func(t *testing.T) {
		if newSubject(t).Provider.Name() == "" {
			t.Fatal("Name() is empty")
		}
	})
	t.Run("status mapping", func(t *testing.T) {
		s := newSubject(t)
		inv := create(t, s, "CT-STATUS")
		for _, want := range contractStatuses {
			s.SetStatus(t, inv, want)
			got, err := s.Provider.GetStatus(ctx, inv)
			if err != nil || got.Status != want {
				t.Errorf("GetStatus after %s = %+v, %v", want, got, err)
				continue
			}
			if !got.Amount.IsZero() && got.Amount != amount {
				t.Errorf("GetStatus amount = %s, want %s", got.Amount, amount)
			}
		}
	})
	t.Run("verify notification", func(t *testing.T) {
		s := newSubject(t)
		inv := create(t, s, "CT-VERIFY")
		ev, err := s.Provider.VerifyWebhook(s.Notification(t, inv, commerce.StatusSettled, amount))
		if err != nil || ev.OrderID != inv || !ev.SignatureVerified || ev.TransactionStatus != commerce.StatusSettled {
			t.Fatalf("signed notification = %+v, %v", ev, err)
		}
		if _, err := s.Provider.VerifyWebhook(s.Forged(t, inv, commerce.StatusSettled, amount)); err == nil {
			t.Fatal("forged notification accepted")
		}
		if _, err := s.Provider.VerifyWebhook([]byte("not json")); err == nil {
			t.Fatal("garbage payload accepted")
		}
	})
	t.Run("settle after confirmation, once", func(t *testing.T) {
		s := newSubject(t)
		inv := create(t, s, "CT-SETTLE")
		st := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
		n := commerce.Notification{Payload: s.Notification(t, inv, commerce.StatusSettled, amount),
			Order: commerce.OrderState{InvoiceID: inv, Amount: amount}}
		s.SetStatus(t, inv, commerce.StatusPending)
		if d, _ := st.Settle(ctx, s.Provider, n); d.Action != commerce.ActionRetryLater {
			t.Fatalf("unconfirmed notification: %s (%s)", d.Action, d.Reason.Code)
		}
		s.SetStatus(t, inv, commerce.StatusSettled)
		settles := 0
		for range 5 {
			d, err := st.Settle(ctx, s.Provider, n)
			if err != nil {
				t.Fatal(err)
			}
			if d.Action == commerce.ActionSettle {
				settles++
			}
		}
		if settles != 1 {
			t.Fatalf("settle decisions over 5 replays = %d, want 1", settles)
		}
		forged := n
		forged.Payload = s.Forged(t, inv, commerce.StatusSettled, amount)
		if d, _ := st.Settle(ctx, s.Provider, forged); d.Reason.Code != commerce.ReasonSignatureInvalid {
			t.Fatalf("forged notification: %s (%s)", d.Action, d.Reason.Code)
		}
	})
	t.Run("amount mismatch", func(t *testing.T) {
		s := newSubject(t)
		inv := create(t, s, "CT-AMOUNT")
		s.SetStatus(t, inv, commerce.StatusSettled)
		st := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
		d, _ := st.Settle(ctx, s.Provider, commerce.Notification{Payload: s.Notification(t, inv, commerce.StatusSettled, amount),
			Order: commerce.OrderState{InvoiceID: inv, Amount: commerce.IDR(149999)}})
		if d.Action != commerce.ActionRejectMismatch || d.Reason.Code != commerce.ReasonAmountMismatch {
			t.Fatalf("wrong expected amount: %s (%s)", d.Action, d.Reason.Code)
		}
	})
	t.Run("status unavailable", func(t *testing.T) {
		s := newSubject(t)
		if s.FailStatus == nil {
			t.Skip("subject cannot inject status failures")
		}
		inv := create(t, s, "CT-DOWN")
		s.SetStatus(t, inv, commerce.StatusSettled)
		s.FailStatus(t, inv)
		st := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
		d, _ := st.Settle(ctx, s.Provider, commerce.Notification{Payload: s.Notification(t, inv, commerce.StatusSettled, amount),
			Order: commerce.OrderState{InvoiceID: inv, Amount: amount}})
		if d.Action != commerce.ActionRetryLater || d.Reason.Code != commerce.ReasonStatusUnavailable {
			t.Fatalf("status API down: %s (%s)", d.Action, d.Reason.Code)
		}
	})
}

// NativeStatus looks st up in table, failing t when it is missing.
func NativeStatus(t *testing.T, table map[commerce.PaymentStatus]string, st commerce.PaymentStatus) string {
	t.Helper()
	v, ok := table[st]
	if !ok {
		t.Fatalf("provider has no native status for %s", st)
	}
	return v
}
