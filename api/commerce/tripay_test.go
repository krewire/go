package commerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTripayProvider(t *testing.T) {
	if _, err := NewTripay(TripayConfig{}); !errors.Is(err, ErrTripayConfig) {
		t.Fatalf("expected ErrTripayConfig for empty config, got %v", err)
	}

	const (
		apiKey   = "dev-api-key"
		privKey  = "dev-private-key"
		merchant = "T12345"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+apiKey {
			t.Errorf("unexpected Authorization header: %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/transaction/create":
			var body tripayCreatePayload
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode create body: %v", err)
			}
			if body.Method != "QRIS" || body.MerchantRef != "ORD-1" || body.Amount != 50000 {
				t.Errorf("unexpected create payload: %+v", body)
			}
			mac := hmac.New(sha256.New, []byte(privKey))
			_, _ = mac.Write([]byte(merchant + "ORD-1" + "50000"))
			wantSig := hex.EncodeToString(mac.Sum(nil))
			if body.Signature != wantSig {
				t.Errorf("signature mismatch: got %q want %q", body.Signature, wantSig)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"reference":    "DEV-T123450001",
					"merchant_ref": "ORD-1",
					"amount":       50000,
					"status":       "UNPAID",
					"checkout_url": "https://tripay.co.id/checkout/DEV-T123450001",
					"expired_time": 1800000000,
				},
			})
		case "/transaction/detail":
			if r.URL.Query().Get("reference") != "DEV-T123450001" {
				t.Errorf("unexpected reference query: %q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"reference":    "DEV-T123450001",
					"merchant_ref": "ORD-1",
					"amount":       50000,
					"status":       "PAID",
					"checkout_url": "https://tripay.co.id/checkout/DEV-T123450001",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := NewTripay(TripayConfig{
		APIKey:       apiKey,
		PrivateKey:   privKey,
		MerchantCode: merchant,
		Sandbox:      true,
		BaseURL:      srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name() != "tripay" {
		t.Fatalf("unexpected name: %s", p.Name())
	}

	// CreatePayment
	res, err := p.CreatePayment(context.Background(), PaymentRequest{
		OrderID: "ORD-1",
		Amount:  Amount{Minor: 50000, Currency: "IDR"},
		Method:  PaymentMethodQRIS,
		Customer: CustomerDetail{
			FirstName: "Budi",
			Email:     "budi@example.com",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.TransactionID != "DEV-T123450001" || res.Status != StatusPending {
		t.Fatalf("unexpected create response: %+v", res)
	}

	// GetStatus
	st, err := p.GetStatus(context.Background(), res.TransactionID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusSettled {
		t.Fatalf("expected StatusSettled, got %s", st.Status)
	}

	// VerifyWebhookSignature (valid)
	payload := []byte(`{"reference":"DEV-T123450001","merchant_ref":"ORD-1","payment_method":"QRIS","total_amount":50000,"status":"PAID"}`)
	mac := hmac.New(sha256.New, []byte(privKey))
	_, _ = mac.Write(payload)
	validSig := hex.EncodeToString(mac.Sum(nil))

	evt, err := p.VerifyWebhookSignature(payload, validSig)
	if err != nil {
		t.Fatal(err)
	}
	if !evt.SignatureVerified || evt.TransactionStatus != StatusSettled || evt.OrderID != "ORD-1" {
		t.Fatalf("unexpected webhook event: %+v", evt)
	}

	// VerifyWebhookSignature (tampered / invalid)
	if _, err := p.VerifyWebhookSignature(payload, "deadbeef"); !errors.Is(err, ErrTripaySignature) {
		t.Fatalf("expected ErrTripaySignature for wrong sig, got %v", err)
	}
	tampered := []byte(`{"reference":"DEV-T123450001","merchant_ref":"ORD-1","payment_method":"QRIS","total_amount":1,"status":"PAID"}`)
	if _, err := p.VerifyWebhookSignature(tampered, validSig); !errors.Is(err, ErrTripaySignature) {
		t.Fatalf("expected ErrTripaySignature for tampered payload, got %v", err)
	}

	// CancelPayment explicitly unsupported
	if err := p.CancelPayment(context.Background(), "ORD-1"); !errors.Is(err, ErrTripayCancelUnsupported) {
		t.Fatalf("expected ErrTripayCancelUnsupported, got %v", err)
	}
}
