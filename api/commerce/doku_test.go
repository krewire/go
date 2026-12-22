package commerce_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/api/commerce"
	"pkg.krewire.com/go/api/commerce/commercetest"
)

const (
	dokuClient = "BRN-0001-TEST"
	dokuSecret = "SK-super-secret-value"
)

var _ commerce.Provider = (*commerce.DOKUProvider)(nil)

var (
	dokuKeyOnce sync.Once
	dokuKey     *rsa.PrivateKey
	dokuKeyPEM  string
)

func testDOKUKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	dokuKeyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		der, _ := x509.MarshalPKCS8PrivateKey(k)
		dokuKey, dokuKeyPEM = k, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	})
	return dokuKey, dokuKeyPEM
}

// dokuClock is a controllable clock for token-expiry tests.
type dokuClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *dokuClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *dokuClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newDOKU(t *testing.T, mutate ...func(*commerce.DOKUConfig)) (*commerce.DOKUProvider, *commercetest.DOKUServer, *dokuClock) {
	t.Helper()
	key, keyPEM := testDOKUKey(t)
	srv := commercetest.NewDOKUServer(t, dokuClient, dokuSecret, &key.PublicKey)
	clock := &dokuClock{now: time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC)}
	cfg := commerce.DOKUConfig{ClientID: dokuClient, SecretKey: dokuSecret, Environment: commerce.DOKUSandbox,
		APIBase: srv.URL, EnabledChannels: []string{"QRIS", "VIRTUAL_ACCOUNT_BCA", "VIRTUAL_ACCOUNT_BRI"},
		SNAPPrivateKeyPEM: keyPEM, Now: clock.Now}
	for _, m := range mutate {
		m(&cfg)
	}
	p, err := commerce.NewDOKUProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p, srv, clock
}

func TestDOKUConfigValidation(t *testing.T) {
	_, keyPEM := testDOKUKey(t)
	base := commerce.DOKUConfig{ClientID: dokuClient, SecretKey: dokuSecret, Environment: commerce.DOKUSandbox,
		EnabledChannels: []string{"QRIS"}}
	cases := []struct {
		name   string
		mutate func(*commerce.DOKUConfig)
		want   string
	}{
		{"empty client", func(c *commerce.DOKUConfig) { c.ClientID = "" }, "ClientID is empty"},
		{"empty secret", func(c *commerce.DOKUConfig) { c.SecretKey = " " }, "SecretKey is empty"},
		{"no env", func(c *commerce.DOKUConfig) { c.Environment = "" }, "Environment must be"},
		{"no channels", func(c *commerce.DOKUConfig) { c.EnabledChannels = nil }, "EnabledChannels is empty"},
		{"prod on sandbox", func(c *commerce.DOKUConfig) {
			c.Environment, c.APIBase = commerce.DOKUProduction, "https://api-sandbox.doku.com"
		}, "production but APIBase points at a sandbox host"},
		{"sandbox on prod", func(c *commerce.DOKUConfig) { c.APIBase = "https://api.doku.com/" }, "sandbox but APIBase points at the production host"},
		{"bad key", func(c *commerce.DOKUConfig) { c.SNAPPrivateKeyPEM = "not a key " + dokuSecret }, "not PEM encoded"},
		{"bad doku key", func(c *commerce.DOKUConfig) { c.DOKUPublicKeyPEM = "#" + dokuSecret }, "neither PEM nor base64"},
	}
	for _, c := range cases {
		cfg := base
		c.mutate(&cfg)
		_, err := commerce.NewDOKUProvider(cfg)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		} else if strings.Contains(err.Error(), dokuSecret) {
			t.Errorf("%s: error leaks the secret", c.name)
		}
	}
	base.SNAPPrivateKeyPEM = keyPEM
	if _, err := commerce.NewDOKUProvider(base); err != nil {
		t.Fatalf("valid config: %v", err)
	}
}

func TestDOKUCreatePaymentAndInvoiceIDs(t *testing.T) {
	ids, err := commerce.NewInvoiceIDMapper(commerce.DOKUInvoiceIDConfig(30, "KW"), &commerce.MemoryInvoiceIDStore{})
	if err != nil {
		t.Fatal(err)
	}
	p, srv, _ := newDOKU(t, func(c *commerce.DOKUConfig) { c.InvoiceIDs = ids })
	ctx := context.Background()
	code := "ORDER/2026-12/000123-with-a-very-long-internal-code"
	res, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: code, Amount: commerce.IDR(150000),
		Method: commerce.PaymentMethodBankTransfer, Customer: commerce.CustomerDetail{FirstName: "Budi", Email: "b@example.com"},
		Items: []commerce.ItemDetail{{ID: "sku", Name: "Kaos", UnitPrice: commerce.IDR(75000), Quantity: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.OrderID) > 30 || !ids.Valid(res.OrderID) || !strings.HasPrefix(res.PaymentURL, srv.URL) {
		t.Fatalf("response = %+v", res)
	}
	if back, err := ids.Resolve(ctx, res.OrderID); err != nil || back != code {
		t.Fatalf("resolve = %q, %v", back, err)
	}
	o, ok := srv.Order(res.OrderID)
	if !ok || o.Amount != 150000 || strings.Join(o.Channels, ",") != "VIRTUAL_ACCOUNT_BCA,VIRTUAL_ACCOUNT_BRI" {
		t.Fatalf("server order = %+v", o)
	}
	reqs := srv.Requests()
	var body map[string]map[string]any
	_ = json.Unmarshal(reqs[len(reqs)-1].Body, &body)
	if amt, _ := json.Marshal(body["order"]["amount"]); string(amt) != "150000" {
		t.Errorf("order.amount on the wire = %s, want integer", amt)
	}
	if _, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "x", Amount: commerce.IDR(1000),
		Items: []commerce.ItemDetail{{ID: "a", UnitPrice: commerce.IDR(999), Quantity: 1}}}); err == nil {
		t.Error("line items that do not add up must be rejected")
	}
}

func TestDOKUChannelNotEnabled(t *testing.T) {
	p, srv, _ := newDOKU(t)
	for _, req := range []commerce.PaymentRequest{
		{OrderID: "A1", Amount: commerce.IDR(1000), Method: commerce.PaymentMethodCreditCard},
		{OrderID: "A2", Amount: commerce.IDR(1000), Metadata: map[string]string{commerce.DOKUChannelsKey: "QRIS,EMONEY_OVO"}},
	} {
		if _, err := p.CreatePayment(context.Background(), req); !errors.Is(err, commerce.ErrChannelNotEnabled) {
			t.Errorf("%s: err = %v", req.OrderID, err)
		}
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d network calls before the channel check", n)
	}
}

func TestDOKUStatusCancelAndReadiness(t *testing.T) {
	p, srv, clock := newDOKU(t)
	ctx := context.Background()
	if _, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "INV1", Amount: commerce.IDR(20000)}); err != nil {
		t.Fatal(err)
	}
	for status, want := range map[string]commerce.PaymentStatus{"PENDING": commerce.StatusPending,
		"FAILED": commerce.StatusPending, "SUCCESS": commerce.StatusSettled, "EXPIRED": commerce.StatusExpired,
		"REFUNDED": commerce.StatusCancelled} {
		srv.SetStatus("INV1", status)
		st, err := p.GetStatus(ctx, "INV1")
		if err != nil || st.Status != want || st.Amount != commerce.IDR(20000) {
			t.Errorf("%s: %+v, %v", status, st, err)
		}
	}
	if r := p.Readiness(); !r.LastStatusOK.Equal(clock.Now()) || r.Environment != commerce.DOKUSandbox ||
		!r.Credentials["secret_key"] || !r.SNAPEnabled {
		t.Errorf("readiness = %+v", r)
	}
	if b, _ := json.Marshal(p.Readiness()); strings.Contains(string(b), dokuSecret) || strings.Contains(string(b), "PRIVATE") {
		t.Error("readiness leaks credentials")
	}
	srv.SetStatus("INV1", "PENDING")
	if err := p.CancelPayment(ctx, "INV1"); err != nil {
		t.Fatal(err)
	}
	if o, _ := srv.Order("INV1"); !o.Cancelled {
		t.Error("order not cancelled")
	}
	if _, err := p.GetStatus(ctx, "MISSING"); err == nil || p.Readiness().LastStatusError == "" {
		t.Error("unknown order must fail and be reported")
	}
}

func TestDOKUCheckoutNotificationSettles(t *testing.T) {
	p, srv, _ := newDOKU(t)
	ctx := context.Background()
	if _, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "INV2", Amount: commerce.IDR(50000)}); err != nil {
		t.Fatal(err)
	}
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	order := commerce.OrderState{InvoiceID: "INV2", Amount: commerce.IDR(50000)}
	payload := func(r *http.Request) []byte {
		b, err := commerce.ReadDOKUNotification(r, 0)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	good := payload(srv.CheckoutNotification("/payments/doku", "INV2", "SUCCESS", 50000))

	// Signed SUCCESS, but DOKU's status API still says PENDING: not paid.
	d, _ := settler.Settle(ctx, p, commerce.Notification{Payload: good, Order: order})
	if d.Action != commerce.ActionRetryLater || d.Reason.StatusSource != commerce.SourceStatusQuery {
		t.Fatalf("unconfirmed notification: %+v", d)
	}
	srv.SetStatus("INV2", "SUCCESS")
	if d, _ = settler.Settle(ctx, p, commerce.Notification{Payload: good, Order: order}); d.Action != commerce.ActionSettle {
		t.Fatalf("confirmed notification: %+v", d)
	}

	tampered := srv.CheckoutNotification("/payments/doku", "INV2", "SUCCESS", 50000)
	tampered.Header.Set("Signature", "HMACSHA256=AAAA"+dokuSecret)
	missing := srv.CheckoutNotification("/payments/doku", "INV2", "SUCCESS", 50000)
	missing.Header.Del("Signature")
	wrongPath := srv.CheckoutNotification("/payments/doku", "INV2", "SUCCESS", 50000)
	wrongPath.URL.Path = "/other"
	for name, r := range map[string]*http.Request{"tampered": tampered, "missing": missing, "path": wrongPath} {
		_, err := p.VerifyWebhook(payload(r))
		if err == nil {
			t.Errorf("%s signature accepted", name)
		} else if strings.Contains(err.Error(), dokuSecret) || strings.Contains(err.Error(), "HMACSHA256=") {
			t.Errorf("%s: error leaks signature or secret: %v", name, err)
		}
	}
	if _, err := p.VerifyWebhook([]byte(`{"order":{}}`)); err == nil {
		t.Error("raw body without envelope must be rejected")
	}
}

func TestDOKUSNAPNotifications(t *testing.T) {
	p, srv, _ := newDOKU(t)
	ctx := context.Background()
	if _, err := p.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "INV3", Amount: commerce.IDR(11500)}); err != nil {
		t.Fatal(err)
	}
	tok, _, err := p.IssueMerchantToken()
	if err != nil {
		t.Fatal(err)
	}
	va := []byte(`{"partnerServiceId":"   77777","customerNo":"000001","virtualAccountNo":"   77777000001",` +
		`"trxId":"INV3","paymentRequestId":"p1","paidAmount":{"value":"11500.00","currency":"IDR"},` +
		`"additionalInfo":{"channel":"VIRTUAL_ACCOUNT_BNI"}}`)
	dd := []byte(`{"originalPartnerReferenceNo":"INV3","originalReferenceNo":"r1","latestTransactionStatus":"00",` +
		`"amount":{"value":"11500.00","currency":"IDR"},"additionalInfo":{"channelId":"DIRECT_DEBIT_BRI"}}`)
	cases := map[string]struct {
		path string
		body []byte
	}{"va": {"/snap/v1.1/transfer-va/payment", va}, "qris": {"/snap/v1.0/qr/qr-mpm-notify", dd},
		"direct debit": {"/snap/v1.0/debit/notify", dd}}
	for name, c := range cases {
		// Default mode: merchant-issued bearer authenticates; X-SIGNATURE is
		// not checked, so even a wrongly signed notification is accepted but
		// never counts as signature evidence.
		raw, _ := commerce.ReadDOKUNotification(commercetest.SNAPNotification(c.path, "unknown-secret", tok, c.body), 0)
		ev, err := p.VerifyWebhook(raw)
		if err != nil || ev.OrderID != "INV3" || ev.Amount != commerce.IDR(11500) ||
			ev.TransactionStatus != commerce.StatusSettled || ev.SignatureVerified {
			t.Fatalf("%s: %+v, %v", name, ev, err)
		}
		for _, bad := range []string{"not-a-token", tok + "x", ""} {
			raw, _ = commerce.ReadDOKUNotification(commercetest.SNAPNotification(c.path, dokuSecret, bad, c.body), 0)
			if _, err := p.VerifyWebhook(raw); err == nil {
				t.Errorf("%s: bearer %q accepted", name, bad)
			}
		}
	}
	// A SNAP notification settles only after the status query confirms it,
	// as in the production integration.
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore(), AcceptSignedNotificationAsEvidence: true}
	raw, _ := commerce.ReadDOKUNotification(commercetest.SNAPNotification("/snap/v1.1/transfer-va/payment", "", tok, va), 0)
	n := commerce.Notification{Payload: raw, Order: commerce.OrderState{InvoiceID: "INV3", Amount: commerce.IDR(11500)}}
	if d, _ := settler.Settle(ctx, p, n); d.Action != commerce.ActionRetryLater {
		t.Fatalf("unconfirmed SNAP notification: %+v", d)
	}
	srv.Fail("GET /orders/v1/status/{invoice}", 503, 1)
	if d, _ := settler.Settle(ctx, p, n); d.Action != commerce.ActionRetryLater || d.Reason.StatusSource == commerce.SourceNotification {
		t.Fatalf("bearer-only notification used as evidence: %+v", d)
	}
	srv.SetStatus("INV3", "SUCCESS")
	if d, _ := settler.Settle(ctx, p, n); d.Action != commerce.ActionSettle {
		t.Fatalf("confirmed SNAP notification: %+v", d)
	}
}

func TestDOKUSNAPNotificationSignatureOptional(t *testing.T) {
	p, _, _ := newDOKU(t, func(c *commerce.DOKUConfig) { c.SNAPVerifyNotificationSignature = true })
	tok, _, _ := p.IssueMerchantToken()
	body := []byte(`{"trxId":"INV4","paidAmount":{"value":"1000.00","currency":"IDR"}}`)
	raw, _ := commerce.ReadDOKUNotification(commercetest.SNAPNotification("/snap/v1.0/transfer-va/payment", dokuSecret, tok, body), 0)
	if ev, err := p.VerifyWebhook(raw); err != nil || !ev.SignatureVerified {
		t.Fatalf("signed notification: %+v, %v", ev, err)
	}
	raw, _ = commerce.ReadDOKUNotification(commercetest.SNAPNotification("/snap/v1.0/transfer-va/payment", "wrong", tok, body), 0)
	if _, err := p.VerifyWebhook(raw); err == nil {
		t.Fatal("bad X-SIGNATURE accepted with signature checking on")
	}
}

func TestDOKUSNAPToken(t *testing.T) {
	p, srv, clock := newDOKU(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	toks := make([]string, 50)
	errs := make([]error, 50)
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			toks[i], errs[i] = p.SNAPAccessToken(ctx)
		}()
	}
	wg.Wait()
	for i := range 50 {
		if errs[i] != nil || toks[i] != "snap-token-1" {
			t.Fatalf("caller %d: %q, %v", i, toks[i], errs[i])
		}
	}
	if n := len(srv.Tokens()); n != 1 {
		t.Fatalf("50 concurrent callers caused %d token requests", n)
	}
	clock.Add(10 * time.Minute) // still valid (900s TTL, 60s skew)
	if tok, _ := p.SNAPAccessToken(ctx); tok != "snap-token-1" {
		t.Errorf("valid token refreshed early: %s", tok)
	}
	clock.Add(5 * time.Minute) // within the refresh skew of expiry
	if tok, err := p.SNAPAccessToken(ctx); err != nil || tok != "snap-token-2" {
		t.Errorf("expiring token not refreshed: %s, %v", tok, err)
	}

	// Signed SNAP request with the cached token.
	srv.Handle("POST /orders/v1.0/transfer-va/status", func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		body, _ = json.Marshal(map[string]string{"virtualAccountNo": "1"})
		want, _ := commerce.DOKUSNAPSymmetricSignature(dokuSecret, r.Method, r.URL.Path, "snap-token-2",
			r.Header.Get("X-TIMESTAMP"), body)
		if r.Header.Get("X-SIGNATURE") != want || r.Header.Get("Authorization") != "Bearer snap-token-2" ||
			r.Header.Get("X-PARTNER-ID") != dokuClient || r.Header.Get("CHANNEL-ID") != "H2H" ||
			r.Header.Get("X-EXTERNAL-ID") == "" {
			commercetest.WriteJSON(w, 401, map[string]string{"responseCode": "4012601", "responseMessage": "Unauthorized"})
			return
		}
		commercetest.WriteJSON(w, 200, map[string]string{"responseCode": "2002600"})
	})
	var out struct{ ResponseCode string }
	if err := p.SNAPRequest(ctx, "POST", "/orders/v1.0/transfer-va/status", "H2H",
		map[string]string{"virtualAccountNo": "1"}, &out); err != nil || out.ResponseCode != "2002600" {
		t.Fatalf("snap request: %+v, %v", out, err)
	}

	srv.RejectAuth(true)
	clock.Add(time.Hour)
	_, err := p.SNAPAccessToken(ctx)
	if !errors.Is(err, commerce.ErrDOKUAuth) {
		t.Fatalf("auth failure = %v", err)
	}
	var de *commerce.DOKUError
	if !errors.As(err, &de) || de.Code != "4017300" || strings.Contains(err.Error(), "snap-token") {
		t.Errorf("typed auth error = %#v", err)
	}
}

func TestDOKUErrorsNeverLeakSecrets(t *testing.T) {
	p, srv, _ := newDOKU(t)
	srv.Handle("POST /checkout/v1/payment", func(w http.ResponseWriter, r *http.Request) {
		commercetest.WriteJSON(w, 500, map[string]any{"error_messages": []string{"internal error"},
			"echo": map[string]string{"signature": r.Header.Get("Signature"), "secret": dokuSecret}})
	})
	_, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: "E1", Amount: commerce.IDR(1000)})
	if err == nil {
		t.Fatal("500 must fail")
	}
	if s := err.Error(); strings.Contains(s, dokuSecret) || strings.Contains(s, "HMACSHA256=") {
		t.Errorf("error leaks secrets: %s", s)
	}
}
