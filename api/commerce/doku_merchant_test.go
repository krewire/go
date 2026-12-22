package commerce_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/api/commerce"
	"pkg.krewire.com/go/api/commerce/commercetest"
)

var (
	dokuSideOnce sync.Once
	dokuSideKey  *rsa.PrivateKey
	dokuSidePub  string // bare base64 body, as copied from the dashboard
)

// dokuSide returns the key pair standing in for DOKU's own key.
func dokuSide() (*rsa.PrivateKey, string) {
	dokuSideOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
		dokuSideKey, dokuSidePub = k, base64.StdEncoding.EncodeToString(der)
	})
	return dokuSideKey, dokuSidePub
}

func withDOKUPublicKey(c *commerce.DOKUConfig) { _, c.DOKUPublicKeyPEM = dokuSide() }

func TestParseDOKUPublicKeyForms(t *testing.T) {
	key, bare := dokuSide()
	der, _ := base64.StdEncoding.DecodeString(bare)
	full := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	pkcs1 := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)}))
	for name, s := range map[string]string{"bare": bare, "pem": full, "pkcs1": pkcs1, "wrapped": bare[:40] + "\n" + bare[40:]} {
		if k, err := commerce.ParseDOKUPublicKey(s); err != nil || k.N.Cmp(key.N) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := commerce.ParseDOKUPublicKey("not a key!"); err == nil {
		t.Error("garbage accepted")
	}
}

func TestDOKUMerchantTokenEndpoint(t *testing.T) {
	p, _, clock := newDOKU(t, withDOKUPublicKey)
	dokuKey, _ := dokuSide()
	merchantKey, _ := testDOKUKey(t)
	h := p.SNAPTokenHandler()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, commercetest.DOKUTokenRequest("/snap/authorization/v1/access-token/b2b", dokuClient, dokuKey, clock.Now()))
	var res struct {
		ResponseCode, ResponseMessage, AccessToken, TokenType string
		ExpiresIn                                             int
		AdditionalInfo                                        *string
	}
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if w.Code != 200 || res.ResponseCode != "2007300" || res.ResponseMessage != "Successful" || res.TokenType != "Bearer" ||
		res.ExpiresIn != 900 || res.AdditionalInfo == nil || *res.AdditionalInfo != "" {
		t.Fatalf("token response %d %s", w.Code, w.Body)
	}
	if w.Header().Get("X-CLIENT-KEY") != dokuClient || w.Header().Get("X-TIMESTAMP") != "2026-12-11T03:00:00Z" {
		t.Errorf("token response headers = %v", w.Header())
	}
	if err := p.VerifyMerchantToken("Bearer " + res.AccessToken); err != nil {
		t.Fatalf("issued token rejected: %v", err)
	}
	clock.Add(899 * time.Second)
	if err := p.VerifyMerchantToken(res.AccessToken); err != nil {
		t.Errorf("token rejected before expiry: %v", err)
	}
	clock.Add(time.Second)
	if err := p.VerifyMerchantToken(res.AccessToken); !errors.Is(err, commerce.ErrDOKUMerchantToken) {
		t.Errorf("expired token: %v", err)
	}

	// Signed by the wrong key (the merchant's own), unsigned, or not POST.
	bad := []*http.Request{
		commercetest.DOKUTokenRequest("/snap/authorization/v1/access-token/b2b", dokuClient, merchantKey, clock.Now()),
		httptest.NewRequest(http.MethodPost, "/snap/authorization/v1/access-token/b2b", nil),
	}
	for i, r := range bad {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 || !strings.Contains(w.Body.String(), `"4017300"`) ||
			!strings.Contains(w.Body.String(), "Unauthorized. Signature") {
			t.Errorf("bad request %d: %d %s", i, w.Code, w.Body)
		}
	}

	// Another provider (different key) rejects this provider's tokens.
	other, _, _ := newDOKU(t, func(c *commerce.DOKUConfig) { c.MerchantTokenSecret = "other" })
	if err := other.VerifyMerchantToken(res.AccessToken); err == nil {
		t.Error("token accepted under a different token secret")
	}
}

func TestDOKUSNAPNotificationHandler(t *testing.T) {
	p, srv, _ := newDOKU(t, withDOKUPublicKey)
	ctx := context.Background()
	if _, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "INV5", Amount: commerce.IDR(25000)}); err != nil {
		t.Fatal(err)
	}
	srv.SetStatus("INV5", "SUCCESS")
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	var decisions []commerce.SettlementDecision
	var fail bool
	h := p.SNAPNotificationHandler(func(ctx context.Context, payload []byte) error {
		if fail {
			return errors.New("database down")
		}
		d, err := settler.Settle(ctx, p, commerce.Notification{Payload: payload,
			Order: commerce.OrderState{InvoiceID: "INV5", Amount: commerce.IDR(25000)}})
		decisions = append(decisions, d)
		return err
	})
	tok, _, _ := p.IssueMerchantToken()
	va := []byte(`{"trxId":"INV5","paidAmount":{"value":"25000.00","currency":"IDR"},` +
		`"virtualAccountData":{"virtualAccountNo":"   88888000005","paidAmount":{"value":"25000.00","currency":"IDR"}}}`)
	notify := []byte(`{"originalPartnerReferenceNo":"INV5","latestTransactionStatus":"00","amount":{"value":"25000.00","currency":"IDR"}}`)
	cases := []struct {
		path, svc string
		body      []byte
	}{
		{"/snap/v1.1/transfer-va/payment", "25", va},
		{"/snap/v1.0/transfer-va/payment", "25", va},
		{"/snap/v1.0/qr/qr-mpm-notify", "52", notify},
		{"/snap/v1.0/debit/notify", "56", notify},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, commercetest.SNAPNotification(c.path, "", tok, c.body))
		var ack map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &ack)
		if w.Code != 200 || string(ack["responseCode"]) != `"200`+c.svc+`00"` || string(ack["responseMessage"]) != `"Successful"` {
			t.Errorf("%s: %d %s", c.path, w.Code, w.Body)
		}
		if echo := ack["virtualAccountData"]; (c.svc == "25") != (echo != nil) ||
			echo != nil && !strings.Contains(string(echo), "88888000005") {
			t.Errorf("%s: virtualAccountData echo = %s", c.path, echo)
		}

		w = httptest.NewRecorder()
		h.ServeHTTP(w, commercetest.SNAPNotification(c.path, "", "forged", c.body))
		if w.Code != 401 || !strings.Contains(w.Body.String(), `"401`+c.svc+`01"`) ||
			!strings.Contains(w.Body.String(), "Invalid Token (B2B)") {
			t.Errorf("%s forged bearer: %d %s", c.path, w.Code, w.Body)
		}
	}
	if len(decisions) != 4 || decisions[0].Action != commerce.ActionSettle ||
		decisions[0].Reason.StatusSource != commerce.SourceStatusQuery {
		t.Fatalf("decisions = %+v", decisions)
	}
	for _, d := range decisions[1:] {
		if d.Action != commerce.ActionIgnoreDuplicate {
			t.Errorf("replayed notification: %+v", d)
		}
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, commercetest.SNAPNotification("/snap/v1.0/unknown", "", tok, va))
	if w.Code != 404 {
		t.Errorf("unknown path: %d", w.Code)
	}
	fail = true
	w = httptest.NewRecorder()
	h.ServeHTTP(w, commercetest.SNAPNotification("/snap/v1.0/debit/notify", "", tok, notify))
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"5005600"`) || strings.Contains(w.Body.String(), "database") {
		t.Errorf("processing failure: %d %s", w.Code, w.Body)
	}
}
