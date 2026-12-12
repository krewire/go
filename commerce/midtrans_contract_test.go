package commerce_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

const midtransKey = "SB-Mid-server-contract"

var _ commerce.Provider = (*commerce.MidtransProvider)(nil)

// midtransFake serves the Midtrans endpoints the adapter already uses, with
// the field names of the existing midtransStatusResponse.
func midtransFake(t *testing.T) (*commercetest.Server, *commerce.MidtransProvider) {
	t.Helper()
	srv := commercetest.NewServer(t)
	srv.Setenv(t, "MIDTRANS_API_BASE")
	p, err := commerce.NewMidtransProvider(commerce.MidtransConfig{
		ServerKey: midtransKey, APIBase: os.Getenv("MIDTRANS_API_BASE"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv, p
}

func midtransStatus(srv *commercetest.Server, orderID, txStatus, gross string) {
	srv.JSON("GET /v2/"+orderID+"/status", http.StatusOK, map[string]string{
		"status_code": "200", "order_id": orderID, "transaction_id": "tx-" + orderID,
		"gross_amount": gross, "transaction_status": txStatus, "payment_type": "qris",
	})
}

func midtransNotification(orderID, txStatus, gross string) []byte {
	b, _ := json.Marshal(map[string]string{
		"order_id": orderID, "transaction_id": "tx-" + orderID, "status_code": "200",
		"gross_amount": gross, "transaction_status": txStatus, "payment_type": "qris",
		"signature_key": commerce.CalculateMidtransSignature(orderID, "200", gross, midtransKey),
	})
	return b
}

func TestMidtransCreatePaymentSendsIntegerAmount(t *testing.T) {
	srv, p := midtransFake(t)
	srv.JSON("POST /snap/v1/transactions", http.StatusOK, map[string]string{"token": "tok", "redirect_url": "https://pay"})
	res, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{
		OrderID: "INV-1", Amount: commerce.IDR(150000),
		Items: []commerce.ItemDetail{{ID: "sku", Name: "Kaos", UnitPrice: commerce.IDR(75000), Quantity: 2}},
	})
	if err != nil || res.Amount != commerce.IDR(150000) {
		t.Fatalf("CreatePayment = %+v, %v", res, err)
	}
	body := string(srv.Requests()[0].Body)
	for _, want := range []string{`"gross_amount":150000`, `"price":75000`} {
		if !strings.Contains(body, want) {
			t.Errorf("snap body %s lacks %s", body, want)
		}
	}
	if strings.Contains(body, "unit_price") {
		t.Errorf("snap body leaks Krewire-only fields: %s", body)
	}
	// Fractional rupiah is rejected locally rather than rounded silently.
	if _, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: "INV-2", GrossAmount: 1000.5}); err == nil {
		t.Error("fractional IDR must be rejected")
	}
}

func TestMidtransGetStatusReportsAmount(t *testing.T) {
	srv, p := midtransFake(t)
	midtransStatus(srv, "INV-1", "settlement", "150000.00")
	st, err := p.GetStatus(context.Background(), "INV-1")
	if err != nil || st.Status != commerce.StatusSettled || st.Amount != commerce.IDR(150000) {
		t.Fatalf("GetStatus = %+v, %v", st, err)
	}
	if got := srv.Requests()[0].Header.Get("Authorization"); !strings.HasPrefix(got, "Basic ") {
		t.Errorf("Authorization = %q", got)
	}
}

func TestMidtransSettleEndToEnd(t *testing.T) {
	srv, p := midtransFake(t)
	s := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	order := commerce.OrderState{InvoiceID: "INV-1", Amount: commerce.IDR(150000)}
	ctx := context.Background()
	note := midtransNotification("INV-1", "settlement", "150000.00")

	// Status API rate-limited: the notification alone is not proof.
	midtransStatus(srv, "INV-1", "settlement", "150000.00")
	srv.Fail("GET /v2/INV-1/status", http.StatusTooManyRequests, 1)
	d, _ := s.Settle(ctx, p, commerce.Notification{Payload: note, Order: order})
	expect(t, d, commerce.ActionRetryLater, commerce.ReasonStatusUnavailable)

	settles := 0
	for range 5 {
		d, err := s.Settle(ctx, p, commerce.Notification{Payload: note, Order: order})
		if err != nil {
			t.Fatal(err)
		}
		if d.Action == commerce.ActionSettle {
			settles++
		}
	}
	if settles != 1 {
		t.Fatalf("settle decisions = %d, want 1", settles)
	}

	// Pending at Midtrans despite a "settlement" notification: never settle.
	midtransStatus(srv, "INV-2", "pending", "150000.00")
	order.InvoiceID = "INV-2"
	d, _ = s.Settle(ctx, p, commerce.Notification{Payload: midtransNotification("INV-2", "settlement", "150000.00"), Order: order})
	expect(t, d, commerce.ActionRetryLater, commerce.ReasonStatusNotConfirmed)
}

// Anyone can compute a signature for an empty or blank key, so a provider
// without a server key must reject it, and Settle must not settle.
func TestMidtransWithoutServerKeyRejectsForgedWebhook(t *testing.T) {
	for _, key := range []string{"", " "} {
		p, err := commerce.NewMidtransProvider(commerce.MidtransConfig{ServerKey: key})
		if err != nil {
			t.Fatal(err)
		}
		forged, _ := json.Marshal(map[string]string{"order_id": "INV-1", "status_code": "200", "gross_amount": "150000.00",
			"transaction_status": "settlement", "currency": "IDR",
			"signature_key": commerce.CalculateMidtransSignature("INV-1", "200", "150000.00", key)})
		if ev, err := p.VerifyWebhook(forged); !errors.Is(err, commerce.ErrProviderNotConfigured) || ev != nil {
			t.Errorf("key %q: event = %+v, %v; want ErrProviderNotConfigured", key, ev, err)
		}
		s := commerce.Settler{Store: commerce.NewMemoryProcessedStore(), AcceptSignedNotificationAsEvidence: true}
		d, err := s.Settle(context.Background(), p, commerce.Notification{Payload: forged,
			Order: commerce.OrderState{InvoiceID: "INV-1", Amount: commerce.IDR(150000)}})
		if err != nil {
			t.Fatal(err)
		}
		expect(t, d, commerce.ActionRejectMismatch, commerce.ReasonSignatureInvalid)
	}
}

func TestMidtransSignatureVerifiedFlag(t *testing.T) {
	_, p := midtransFake(t)
	ev, err := p.VerifyWebhook(midtransNotification("INV-1", "settlement", "150000.00"))
	if err != nil || !ev.SignatureVerified || ev.Amount != commerce.IDR(150000) {
		t.Fatalf("event = %+v, %v", ev, err)
	}
	if _, err := commerce.NewMidtransProvider(commerce.MidtransConfig{APIBase: "ftp://x"}); err == nil {
		t.Error("invalid API base must be rejected")
	}
}
