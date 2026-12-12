package commerce_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

const (
	xenditKey   = "xnd_development_secret-test-key"
	xenditToken = "callback-token-secret-value"
)

var (
	_ commerce.Provider = (*commerce.XenditProvider)(nil)
	_ commerce.Refunder = (*commerce.XenditProvider)(nil)
)

func newXendit(t *testing.T, mutate ...func(*commerce.XenditConfig)) (*commerce.XenditProvider, *commercetest.XenditServer) {
	t.Helper()
	srv := commercetest.NewXenditServer(t, xenditKey)
	srv.Setenv(t, "XENDIT_API_BASE")
	cfg := commerce.XenditConfig{SecretKey: xenditKey, CallbackToken: xenditToken, Environment: commerce.XenditTest,
		APIBase: os.Getenv("XENDIT_API_BASE"), Sessions: &commerce.MemoryXenditSessionStore{},
		Now: func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) }}
	for _, m := range mutate {
		m(&cfg)
	}
	p, err := commerce.NewXenditProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p, srv
}

func xenditCreate(t *testing.T, p *commerce.XenditProvider, order string, amount int64) string {
	t.Helper()
	res, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: order, Amount: commerce.IDR(amount)})
	if err != nil {
		t.Fatal(err)
	}
	return res.OrderID
}

func xenditPayload(t *testing.T, r *http.Request) []byte {
	t.Helper()
	b, err := commerce.ReadXenditNotification(r, 0)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestXenditConfigValidation(t *testing.T) {
	base := commerce.XenditConfig{SecretKey: xenditKey, CallbackToken: xenditToken, Environment: commerce.XenditTest,
		Sessions: &commerce.MemoryXenditSessionStore{}}
	cases := []struct {
		name   string
		mutate func(*commerce.XenditConfig)
		want   string
	}{
		{"empty key", func(c *commerce.XenditConfig) { c.SecretKey = " " }, "SecretKey is empty"},
		{"empty token", func(c *commerce.XenditConfig) { c.CallbackToken = "" }, "CallbackToken is empty"},
		{"no store", func(c *commerce.XenditConfig) { c.Sessions = nil }, "Sessions is nil"},
		{"no env", func(c *commerce.XenditConfig) { c.Environment = "sandbox" }, "Environment must be"},
		{"live key in test", func(c *commerce.XenditConfig) { c.SecretKey = "xnd_production_" + xenditKey }, `"xnd_development"`},
		{"test key in live", func(c *commerce.XenditConfig) { c.Environment = commerce.XenditLive }, `"xnd_production"`},
		{"bad base", func(c *commerce.XenditConfig) { c.APIBase = "ftp://x" }, "not an http(s) URL"},
		{"live over http", func(c *commerce.XenditConfig) {
			c.Environment, c.SecretKey, c.APIBase = commerce.XenditLive, "xnd_production_"+xenditKey, "http://api.example.com"
		}, "not https"},
		{"country", func(c *commerce.XenditConfig) { c.Country = "US" }, `Country "US"`},
	}
	for _, c := range cases {
		cfg := base
		c.mutate(&cfg)
		_, err := commerce.NewXenditProvider(cfg)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		} else if strings.Contains(err.Error(), xenditKey) || strings.Contains(err.Error(), xenditToken) {
			t.Errorf("%s: error leaks a credential", c.name)
		}
	}
	if _, err := commerce.NewXenditProvider(base); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	base.SecretKey, base.SkipKeyPrefixCheck = "custom-key", true
	if _, err := commerce.NewXenditProvider(base); err != nil {
		t.Fatalf("SkipKeyPrefixCheck: %v", err)
	}
}

func TestXenditStatusMapIsAuditableData(t *testing.T) {
	if err := commerce.ValidateStatusMap(commerce.XenditStatusMap); err != nil {
		t.Fatal(err)
	}
	documented := []string{"ACTIVE", "COMPLETED", "EXPIRED", "CANCELED"} // Payment_Session_SessionStatus
	for _, s := range documented {
		n := 0
		for _, m := range commerce.XenditStatusMap {
			if m.ProviderStatus == s {
				n++
				if !strings.HasPrefix(m.DocURL, "https://docs.xendit.co/") {
					t.Errorf("%s: doc link %q", s, m.DocURL)
				}
			}
		}
		if n != 1 {
			t.Errorf("%s mapped %d times, want 1", s, n)
		}
	}
	if len(commerce.XenditStatusMap) != len(documented) {
		t.Errorf("table has undocumented rows: %+v", commerce.XenditStatusMap)
	}
	b, _ := json.Marshal(commerce.XenditStatusMap)
	for _, f := range []string{`"provider_status":"COMPLETED"`, `"status":"settled"`, `"doc_url":"https://docs.xendit.co/`} {
		if !strings.Contains(string(b), f) {
			t.Errorf("exported table JSON lacks %s", f)
		}
	}
	dup := append([]commerce.StatusMapping{}, commerce.XenditStatusMap...)
	dup = append(dup, commerce.StatusMapping{Provider: "xendit", Object: commerce.XenditSessionStatusObject,
		ProviderStatus: "ACTIVE", Status: commerce.StatusSettled, DocURL: "x"})
	if commerce.ValidateStatusMap(dup) == nil {
		t.Error("a status mapped twice must be rejected")
	}
}

func TestXenditUnknownStatusNeverSettles(t *testing.T) {
	p, srv := newXendit(t)
	ctx := context.Background()
	inv := xenditCreate(t, p, "ORD-UNK", 50000)
	for _, s := range []string{"PAID", "SETTLED", "completed", ""} {
		srv.SetStatus(inv, s)
		_, err := p.GetStatus(ctx, inv)
		var ue *commerce.UnknownStatusError
		if !errors.Is(err, commerce.ErrUnknownProviderStatus) || !errors.As(err, &ue) || ue.Provider != "xendit" {
			t.Errorf("status %q: err = %v", s, err)
		}
	}
	srv.SetStatus(inv, "PAID")
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore(), AcceptSignedNotificationAsEvidence: true}
	order := commerce.OrderState{InvoiceID: inv, Amount: commerce.IDR(50000)}
	note := xenditPayload(t, srv.Notification(xenditToken, commerce.XenditEventSessionCompleted, inv, "COMPLETED"))
	if d, _ := settler.Settle(ctx, p, commerce.Notification{Payload: note, Order: order}); d.Action == commerce.ActionSettle {
		t.Fatalf("unknown confirmed status settled: %+v", d)
	}
	bad := xenditPayload(t, srv.Notification(xenditToken, commerce.XenditEventSessionCompleted, inv, "PAID"))
	if _, err := p.VerifyWebhook(bad); !errors.Is(err, commerce.ErrUnknownProviderStatus) {
		t.Errorf("unknown notified status: %v", err)
	}
}

func TestXenditCreatePaymentWire(t *testing.T) {
	p, srv := newXendit(t, func(c *commerce.XenditConfig) {
		c.SessionTTL, c.AllowedChannels = time.Hour, []string{"QRIS", "DANA"}
	})
	res, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: "ORDER/2026-12/000123",
		Amount: commerce.IDR(150000), CallbackURL: "https://shop.example/paid",
		Metadata: map[string]string{commerce.XenditChannelsKey: "qris"},
		Items:    []commerce.ItemDetail{{ID: "sku", Name: "Kaos", UnitPrice: commerce.IDR(75000), Quantity: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.OrderID != "ORDER/2026-12/000123" || !strings.HasPrefix(res.TransactionID, "ps-") || res.Status != commerce.StatusPending ||
		res.Amount != commerce.IDR(150000) || !strings.Contains(res.PaymentURL, res.TransactionID) || res.ExpiryTime.IsZero() {
		t.Fatalf("response = %+v", res)
	}
	req := srv.Requests()[0]
	user, pass, ok := (&http.Request{Header: req.Header}).BasicAuth()
	if !ok || user != xenditKey || pass != "" || req.Path != "/sessions" {
		t.Fatalf("auth/path = %v %q %q %s", ok, user, pass, req.Path)
	}
	body := string(req.Body)
	for _, want := range []string{`"reference_id":"ORDER/2026-12/000123"`, `"session_type":"PAY"`, `"mode":"PAYMENT_LINK"`,
		`"amount":150000`, `"currency":"IDR"`, `"country":"ID"`, `"capture_method":"AUTOMATIC"`,
		`"allowed_payment_channels":["QRIS"]`, `"expires_at":"2026-12-12T11:00:00Z"`, `"net_unit_amount":75000`,
		`"success_return_url":"https://shop.example/paid"`, `"category":"GENERAL"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body %s lacks %s", body, want)
		}
	}
	n := len(srv.Requests())
	for _, bad := range []commerce.PaymentRequest{
		{OrderID: "X1", Amount: commerce.IDR(1000), Metadata: map[string]string{commerce.XenditChannelsKey: "OVO"}},
		{OrderID: "X2", GrossAmount: 1000.5},
		{OrderID: strings.Repeat("x", 65), Amount: commerce.IDR(1000)},
		{OrderID: "X3", Amount: commerce.NewAmount(1000, "JPY")},
	} {
		if _, err := p.CreatePayment(context.Background(), bad); err == nil {
			t.Errorf("%s: invalid request accepted", bad.OrderID)
		}
	}
	if len(srv.Requests()) != n {
		t.Error("invalid requests reached the network")
	}
}

func TestXenditLiveRejectsTestModeLink(t *testing.T) {
	srv := commercetest.NewXenditServer(t, "xnd_production_k")
	p, err := commerce.NewXenditProvider(commerce.XenditConfig{SecretKey: "xnd_production_k", CallbackToken: "t",
		Environment: commerce.XenditLive, APIBase: srv.URL, Sessions: &commerce.MemoryXenditSessionStore{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: "L1", Amount: commerce.IDR(1000)}); err == nil ||
		!strings.Contains(err.Error(), "test-mode") {
		t.Fatalf("staging link in live mode: %v", err)
	}
	srv.LinkHost = "xen.to"
	if _, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: "L2", Amount: commerce.IDR(1000)}); err != nil {
		t.Fatal(err)
	}
}

func TestXenditReadOnlyMode(t *testing.T) {
	store := &commerce.MemoryXenditSessionStore{}
	p, srv := newXendit(t, func(c *commerce.XenditConfig) { c.Sessions = store })
	inv := xenditCreate(t, p, "ORD-OLD", 20000)
	ro, err := commerce.NewXenditProvider(commerce.XenditConfig{SecretKey: xenditKey, CallbackToken: xenditToken,
		Environment: commerce.XenditTest, APIBase: srv.URL, Sessions: store, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	n := len(srv.Requests())
	if _, err := ro.CreatePayment(ctx, commerce.PaymentRequest{OrderID: "NEW", Amount: commerce.IDR(1000)}); !errors.Is(err, commerce.ErrProviderReadOnly) {
		t.Fatalf("read-only CreatePayment: %v", err)
	}
	if len(srv.Requests()) != n {
		t.Error("read-only CreatePayment called the API")
	}
	srv.SetStatus(inv, "COMPLETED")
	if st, err := ro.GetStatus(ctx, inv); err != nil || st.Status != commerce.StatusSettled {
		t.Fatalf("read-only GetStatus: %+v, %v", st, err)
	}
	note := xenditPayload(t, srv.Notification(xenditToken, commerce.XenditEventSessionCompleted, inv, ""))
	if ev, err := ro.VerifyWebhook(note); err != nil || ev.OrderID != inv {
		t.Fatalf("read-only VerifyWebhook: %+v, %v", ev, err)
	}
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	d, _ := settler.Settle(ctx, ro, commerce.Notification{Payload: note, Order: commerce.OrderState{InvoiceID: inv, Amount: commerce.IDR(20000)}})
	if d.Action != commerce.ActionSettle || !ro.Readiness().ReadOnly {
		t.Fatalf("late notification on read-only adapter: %+v", d)
	}
}

func TestXenditCallbackTokenVerification(t *testing.T) {
	p, srv := newXendit(t)
	inv := xenditCreate(t, p, "ORD-CB", 10000)
	srv.SetStatus(inv, "COMPLETED")
	ev, err := p.VerifyWebhook(xenditPayload(t, srv.Notification(xenditToken, commerce.XenditEventSessionCompleted, inv, "")))
	if err != nil || !ev.SignatureVerified || ev.TransactionStatus != commerce.StatusSettled || ev.TransactionID == "" {
		t.Fatalf("valid token: %+v, %v", ev, err)
	}
	if strings.Contains(string(ev.RawPayload), xenditToken) || ev.SignatureKey != "" {
		t.Error("event keeps the callback token")
	}
	for name, payload := range map[string][]byte{
		"missing":     xenditPayload(t, srv.Notification("", commerce.XenditEventSessionCompleted, inv, "")),
		"wrong":       xenditPayload(t, srv.Notification(strings.ToUpper(xenditToken), commerce.XenditEventSessionCompleted, inv, "")),
		"prefix":      xenditPayload(t, srv.Notification(xenditToken[:10], commerce.XenditEventSessionCompleted, inv, "")),
		"longer":      xenditPayload(t, srv.Notification(xenditToken+"0", commerce.XenditEventSessionCompleted, inv, "")),
		"raw body":    []byte(`{"event":"payment_session.completed","data":{}}`),
		"other event": xenditPayload(t, srv.Notification(xenditToken, "payment.capture", inv, "")),
	} {
		_, err := p.VerifyWebhook(payload)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), xenditToken) {
			t.Errorf("%s: error leaks the token", name)
		}
	}
	settler := commerce.Settler{Store: commerce.NewMemoryProcessedStore()}
	forged := xenditPayload(t, srv.Notification("guess", commerce.XenditEventSessionCompleted, inv, ""))
	d, _ := settler.Settle(context.Background(), p, commerce.Notification{Payload: forged,
		Order: commerce.OrderState{InvoiceID: inv, Amount: commerce.IDR(10000)}})
	if d.Action != commerce.ActionRejectMismatch || d.Reason.Code != commerce.ReasonSignatureInvalid {
		t.Fatalf("forged token: %+v", d)
	}
}

func TestXenditCancelStatusAndReadiness(t *testing.T) {
	p, srv := newXendit(t)
	ctx := context.Background()
	inv := xenditCreate(t, p, "ORD-CANCEL", 30000)
	if err := p.CancelPayment(ctx, inv); err != nil {
		t.Fatal(err)
	}
	if s, _ := srv.Session(inv); s.Status != "CANCELED" {
		t.Fatalf("session status = %s", s.Status)
	}
	var xe *commerce.XenditError
	if err := p.CancelPayment(ctx, inv); !errors.As(err, &xe) || xe.HTTPStatus != 422 || xe.Code != "INVALID_SESSION_STATUS" {
		t.Fatalf("cancel twice: %v", err)
	}
	if st, err := p.GetStatus(ctx, inv); err != nil || st.Status != commerce.StatusCancelled || st.Amount != commerce.IDR(30000) {
		t.Fatalf("GetStatus = %+v, %v", st, err)
	}
	r := p.Readiness()
	if r.LastStatusOK.IsZero() || !r.Credentials["secret_key"] || !r.Credentials["callback_token"] || r.Environment != commerce.XenditTest {
		t.Errorf("readiness = %+v", r)
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), xenditKey) || strings.Contains(string(b), xenditToken) {
		t.Error("readiness leaks credentials")
	}
	n := len(srv.Requests())
	if _, err := p.GetStatus(ctx, "NEVER-CREATED"); !errors.Is(err, commerce.ErrXenditSessionUnknown) || len(srv.Requests()) != n {
		t.Errorf("an order without a recorded session must fail before any request: %v", err)
	}
	if _, err := p.GetStatus(ctx, "ps-000000000000000000000999"); err == nil || p.Readiness().LastStatusError == "" {
		t.Error("unknown session must fail and be reported")
	}
	wrong, _ := commerce.NewXenditProvider(commerce.XenditConfig{SecretKey: "xnd_development_other", CallbackToken: "t",
		Environment: commerce.XenditTest, APIBase: srv.URL, Sessions: &commerce.MemoryXenditSessionStore{}})
	s, _ := srv.Session(inv)
	if _, err := wrong.GetStatus(ctx, s.ID); !errors.Is(err, commerce.ErrXenditAuth) {
		t.Errorf("bad key: %v", err)
	}
}

func TestXenditRefund(t *testing.T) {
	p, srv := newXendit(t)
	ctx := context.Background()
	inv := xenditCreate(t, p, "ORD-RF", 80000)
	req := commerce.RefundRequest{OrderID: inv, Amount: commerce.IDR(30000), IdempotencyKey: "rf-ORD-RF-1"}
	if _, err := p.Refund(ctx, req); err == nil {
		t.Fatal("refund of an unpaid session must fail")
	}
	srv.SetStatus(inv, "COMPLETED")
	policy := commerce.RefundPolicy{Threshold: commerce.IDR(10000), Approve: func(context.Context, commerce.RefundRequest) (commerce.RefundApproval, error) {
		return commerce.RefundApproval{Approved: true, Approver: "ops"}, nil
	}}
	res, err := policy.Refund(ctx, p, req)
	if err != nil || res.Status != commerce.RefundSucceeded || res.Amount != commerce.IDR(30000) ||
		!strings.HasPrefix(res.RefundID, "rfd-") || res.Approval == nil || !res.Approval.Approved {
		t.Fatalf("refund = %+v, %v", res, err)
	}
	last := srv.Requests()[len(srv.Requests())-1]
	if last.Path != "/v3/refunds" || last.Header.Get("api-version") != "2024-11-11" {
		t.Fatalf("refund request %s %v", last.Path, last.Header)
	}
	for _, want := range []string{`"reference_id":"rf-ORD-RF-1"`, `"payment_id":"py-`, `"amount":30000`, `"reason":"REQUESTED_BY_CUSTOMER"`} {
		if !strings.Contains(string(last.Body), want) {
			t.Errorf("refund body %s lacks %s", last.Body, want)
		}
	}
	var xe *commerce.XenditError
	if _, err := p.Refund(ctx, req); !errors.As(err, &xe) || xe.Code != "DUPLICATE_ERROR" {
		t.Errorf("replayed reference_id: %v", err)
	}
	for name, bad := range map[string]commerce.RefundRequest{
		"no key":    {OrderID: inv, Amount: commerce.IDR(1000)},
		"no amount": {OrderID: inv, IdempotencyKey: "k"},
		"reason":    {OrderID: inv, Amount: commerce.IDR(1000), IdempotencyKey: "k2", Metadata: map[string]string{commerce.XenditRefundReasonKey: "BORED"}},
	} {
		if _, err := p.Refund(ctx, bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	srv.SetPaymentID(inv, "py-norefund-1")
	if _, err := p.Refund(ctx, commerce.RefundRequest{OrderID: inv, Amount: commerce.IDR(1000), IdempotencyKey: "k3"}); !errors.Is(err, commerce.ErrRefundUnsupported) {
		t.Errorf("unsupported channel: %v", err)
	}
}

func TestXenditErrorsNeverLeakSecrets(t *testing.T) {
	p, srv := newXendit(t)
	srv.Handle("POST /sessions", func(w http.ResponseWriter, r *http.Request) {
		commercetest.WriteJSON(w, 500, map[string]any{"error_code": "SERVER_ERROR", "message": "Something unexpected happened",
			"echo": r.Header.Get("Authorization") + xenditKey})
	})
	_, err := p.CreatePayment(context.Background(), commerce.PaymentRequest{OrderID: "E1", Amount: commerce.IDR(1000)})
	var xe *commerce.XenditError
	if !errors.As(err, &xe) || xe.Code != "SERVER_ERROR" {
		t.Fatalf("500: %v", err)
	}
	if s := err.Error(); strings.Contains(s, xenditKey) || strings.Contains(s, "Basic ") {
		t.Errorf("error leaks credentials: %s", s)
	}
}

// TestXenditEndpointsCiteDocs keeps every endpoint and header tied to the
// Xendit documentation page it came from.
func TestXenditEndpointsCiteDocs(t *testing.T) {
	var src strings.Builder
	for _, f := range []string{"xendit.go", "xendit_session.go", "xendit_notify.go", "xendit_store.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	for _, want := range []string{
		"https://docs.xendit.co/apidocs/create-session", "https://docs.xendit.co/apidocs/get-session",
		"https://docs.xendit.co/apidocs/cancel-session", "https://docs.xendit.co/apidocs/create-a-refund",
		"https://docs.xendit.co/docs/handling-webhooks", "https://docs.xendit.co/api-reference/",
		"https://docs.xendit.co/apidocs/webhook-notification-sent-defined-webhook-url-updates-payment-session",
	} {
		if !strings.Contains(src.String(), want) {
			t.Errorf("adapter does not cite %s", want)
		}
	}
}
