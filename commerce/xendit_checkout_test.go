package commerce_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/krewire/krewire/commerce"
)

// TestXenditBehindUnchangedCheckout proves the provider can be switched
// without touching checkout or order code: the order keeps its own invoice ID.
func TestXenditBehindUnchangedCheckout(t *testing.T) {
	f := newFixture(t)
	p, srv := newXendit(t, func(c *commerce.XenditConfig) {
		c.MethodChannels = map[commerce.PaymentMethod][]string{commerce.PaymentMethodQRIS: {"QRIS"}}
	})
	f.co.Provider = p
	ctx := context.Background()
	creq := digitalRequest("xendit-1")
	creq.Method = commerce.PaymentMethodQRIS
	res, err := f.co.Submit(ctx, creq)
	if err != nil {
		t.Fatal(err)
	}
	o := res.Order
	if strings.HasPrefix(o.InvoiceID, "ps-") || !strings.HasPrefix(o.TransactionID, "ps-") || o.PaymentURL == "" {
		t.Fatalf("order = %+v", o)
	}
	srv.SetStatus(o.InvoiceID, "COMPLETED")
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	note := xenditPayload(t, srv.Notification(xenditToken, commerce.XenditEventSessionCompleted, o.InvoiceID, ""))
	for i, applied := range []bool{true, false} {
		_, got, err := f.svc.SettleWebhook(ctx, settler, p, note)
		if err != nil || got.Applied != applied || got.Order.Status != commerce.OrderPaid {
			t.Fatalf("webhook %d: %+v, %v", i, got, err)
		}
	}
}

func TestXenditCreatePaymentIsIdempotent(t *testing.T) {
	p, srv := newXendit(t)
	ctx := context.Background()
	req := commerce.PaymentRequest{OrderID: "ORD-ID", Amount: commerce.IDR(5000)}
	first, err := p.CreatePayment(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := p.CreatePayment(ctx, req)
	if err != nil || again.TransactionID != first.TransactionID || again.PaymentURL != first.PaymentURL {
		t.Fatalf("retry created another session: %+v, %v", again, err)
	}
	// A new amount replaces the open session, so only one can be paid.
	req.Amount = commerce.IDR(6000)
	second, err := p.CreatePayment(ctx, req)
	if err != nil || second.TransactionID == first.TransactionID {
		t.Fatalf("new amount: %+v, %v", second, err)
	}
	if s, _ := srv.Session(first.TransactionID); s.Status != "CANCELED" {
		t.Errorf("superseded session is %s", s.Status)
	}
	// An expired session is replaced; a payment on the older link still counts.
	srv.SetStatus(second.TransactionID, "EXPIRED")
	third, err := p.CreatePayment(ctx, req)
	if err != nil || third.TransactionID == second.TransactionID {
		t.Fatalf("after expiry: %+v, %v", third, err)
	}
	srv.SetStatus(second.TransactionID, "COMPLETED")
	if st, err := p.GetStatus(ctx, "ORD-ID"); err != nil || st.Status != commerce.StatusSettled || st.TransactionID != second.TransactionID {
		t.Fatalf("older paid session missed: %+v, %v", st, err)
	}
	if res, err := p.CreatePayment(ctx, req); err != nil || res.Status != commerce.StatusSettled {
		t.Errorf("paid order got a new payment: %+v, %v", res, err)
	}
	req.Amount = commerce.IDR(7000)
	if _, err := p.CreatePayment(ctx, req); err == nil {
		t.Error("a paid order must not be charged another amount")
	}
}

// brokenSessions fails to record sessions.
type brokenSessions struct {
	commerce.MemoryXenditSessionStore
}

func (*brokenSessions) AddSession(context.Context, string, string) error {
	return errors.New("db down")
}

func TestXenditUnrecordedSessionIsCancelled(t *testing.T) {
	p, srv := newXendit(t, func(c *commerce.XenditConfig) { c.Sessions = &brokenSessions{} })
	if _, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: "ORD-DB", Amount: commerce.IDR(1000)}); err == nil {
		t.Fatal("a session that cannot be confirmed later must not be offered")
	}
	if s, _ := srv.Session("ORD-DB"); s.Status != "CANCELED" {
		t.Errorf("session is %s", s.Status)
	}
}

func TestXenditMethodChannels(t *testing.T) {
	p, srv := newXendit(t, func(c *commerce.XenditConfig) {
		c.MethodChannels = map[commerce.PaymentMethod][]string{commerce.PaymentMethodCreditCard: {"CARDS"}}
	})
	ctx := context.Background()
	if _, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "M1", Amount: commerce.IDR(1000),
		Method: commerce.PaymentMethodCreditCard}); err != nil {
		t.Fatal(err)
	}
	if s, _ := srv.Session("M1"); strings.Join(s.Channels, ",") != "CARDS" {
		t.Errorf("channels = %v", s.Channels)
	}
	if _, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "M2", Amount: commerce.IDR(1000),
		Method: commerce.PaymentMethodEWallet}); !errors.Is(err, commerce.ErrChannelNotEnabled) {
		t.Errorf("unconfigured method: %v", err)
	}
}
