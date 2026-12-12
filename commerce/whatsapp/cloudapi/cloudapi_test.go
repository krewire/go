package cloudapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/whatsapp"
	"github.com/krewire/krewire/commerce/whatsapp/cloudapi"
	"github.com/krewire/krewire/commerce/whatsapp/whatsapptest"
)

const (
	phoneID = "106540352242922"
	secret  = "app-secret"
	verify  = "verify-me"
)

func newClient(t *testing.T) (*cloudapi.Client, *whatsapptest.Server) {
	t.Helper()
	srv := whatsapptest.NewServer(t)
	srv.SetToken("tok")
	c, err := cloudapi.New(cloudapi.Config{PhoneNumberID: phoneID, AccessToken: "tok", AppSecret: secret,
		VerifyToken: verify, APIBase: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return c, srv
}

func TestSendText(t *testing.T) {
	c, srv := newClient(t)
	res, err := c.Send(context.Background(), whatsapp.Message{To: "0812-3456-7890", Text: "Halo"})
	if err != nil || res.ProviderID == "" || res.Recipient != "6281234567890" {
		t.Fatalf("send = %+v, %v", res, err)
	}
	s := srv.Sent()[0]
	if s.PhoneNumberID != phoneID || s.To != "+6281234567890" || s.Type != "text" ||
		s.Body["recipient_type"] != "individual" || s.Body["text"].(map[string]any)["body"] != "Halo" {
		t.Fatalf("wire = %+v", s)
	}
	if s.Header.Get("Authorization") != "Bearer tok" || s.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("headers = %v", s.Header)
	}
	if _, err := c.Send(context.Background(), whatsapp.Message{To: "0812-3456-7890"}); !errors.Is(err, commerce.ErrValidation) {
		t.Fatalf("empty text: %v", err)
	}
}

func TestSendTemplate(t *testing.T) {
	c, srv := newClient(t)
	_, err := c.SendTemplate(context.Background(), whatsapp.TemplateMessage{To: "+6281234567890", Name: "order_update",
		Language: "id", Body: []whatsapp.TemplateParam{{Name: "first_name", Text: "Siti"}}})
	if err != nil {
		t.Fatal(err)
	}
	tpl := srv.Sent()[0].Body["template"].(map[string]any)
	comp := tpl["components"].([]any)[0].(map[string]any)
	p := comp["parameters"].([]any)[0].(map[string]any)
	if tpl["name"] != "order_update" || tpl["language"].(map[string]any)["code"] != "id" || comp["type"] != "body" ||
		p["type"] != "text" || p["text"] != "Siti" || p["parameter_name"] != "first_name" {
		t.Fatalf("template wire = %v", tpl)
	}
	for _, bad := range []whatsapp.TemplateMessage{
		{To: "+6281234567890", Name: "Order-Update", Language: "id"},
		{To: "+6281234567890", Name: "ok", Language: ""},
		{To: "+6281234567890", Name: "ok", Language: "id", Body: []whatsapp.TemplateParam{{Name: "First", Text: "x"}}},
		{To: "+6281234567890", Name: strings.Repeat("a", 513), Language: "id"},
	} {
		if _, err := c.SendTemplate(context.Background(), bad); !errors.Is(err, commerce.ErrValidation) {
			t.Errorf("%+v: %v", bad.Name, err)
		}
	}
}

func TestErrorClassification(t *testing.T) {
	c, srv := newClient(t)
	ctx := context.Background()
	msg := whatsapp.Message{To: "+6281234567890", Text: "x"}
	cases := []struct {
		fault     whatsapptest.Fault
		code      string
		retryable bool
	}{
		{whatsapptest.Fault{Code: 130429, Message: "(#130429) Rate limit hit"}, "130429", true},
		{whatsapptest.Fault{Code: 131056, Message: "pair rate limit"}, "131056", true},
		{whatsapptest.Fault{Code: 131050, Message: "stopped marketing"}, "131050", false},
		{whatsapptest.Fault{Code: 132001, Message: "template does not exist"}, "132001", false},
		{whatsapptest.Fault{HTTPStatus: 503}, "", true},
		{whatsapptest.Fault{Disconnect: true}, "", true},
	}
	for _, tc := range cases {
		srv.FailNext(tc.fault)
		_, err := c.Send(ctx, msg)
		var se *whatsapp.SendError
		if !errors.As(err, &se) || se.Code != tc.code || se.Retryable != tc.retryable || whatsapp.IsRetryable(err) != tc.retryable {
			t.Errorf("%+v: %v", tc.fault, err)
		}
		if tc.fault.Disconnect && !errors.Is(err, whatsapp.ErrDisconnected) {
			t.Errorf("disconnect not ErrDisconnected: %v", err)
		}
	}
	srv.SetToken("other")
	if _, err := c.Send(ctx, msg); whatsapp.IsRetryable(err) {
		t.Fatalf("expired token must not retry: %v", err)
	}
}

func TestStatus(t *testing.T) {
	c, srv := newClient(t)
	ctx := context.Background()
	if st, err := c.Status(ctx); err != nil || st.Health != whatsapp.HealthConnected || st.Detail["quality_rating"] != "GREEN" {
		t.Fatalf("status = %+v, %v", st, err)
	}
	srv.SetPhoneStatus("FLAGGED")
	if st, _ := c.Status(ctx); st.Health != whatsapp.HealthDegraded {
		t.Fatalf("flagged = %+v", st)
	}
	srv.SetDown(true)
	if st, err := c.Status(ctx); err == nil || st.Health != whatsapp.HealthDisconnected {
		t.Fatalf("down = %+v, %v", st, err)
	}
}

func TestHandshake(t *testing.T) {
	c, _ := newClient(t)
	cases := map[string]int{
		"/wh?hub.mode=subscribe&hub.verify_token=" + verify + "&hub.challenge=1158201444": 200,
		"/wh?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=1":                   403,
		"/wh?hub.mode=unsubscribe&hub.verify_token=" + verify + "&hub.challenge=1":        403,
	}
	for target, want := range cases {
		w := httptest.NewRecorder()
		if !c.Handshake(w, httptest.NewRequest(http.MethodGet, target, nil)) || w.Code != want {
			t.Errorf("%s: code %d", target, w.Code)
		}
		if want == 200 && w.Body.String() != "1158201444" {
			t.Errorf("challenge = %q", w.Body.String())
		}
	}
	if c.Handshake(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/wh", nil)) {
		t.Fatal("POST is not a handshake")
	}
}

func TestParseVerifiesSignature(t *testing.T) {
	c, _ := newClient(t)
	at := time.Unix(1749416383, 0).UTC()
	body := whatsapptest.Inbound(phoneID, "6281234567890", "Siti", "wamid.in1", "Halo, kak", at)
	if cloudapi.Sign(secret, body) != whatsapptest.Signature(secret, body) {
		t.Fatal("Sign disagrees with the fake")
	}
	r := whatsapptest.WebhookRequest("/wh", secret, body)
	ev, err := c.Parse(r, body)
	if err != nil || len(ev) != 1 {
		t.Fatalf("parse = %v, %v", ev, err)
	}
	want := whatsapp.Event{Kind: whatsapp.EventMessage, Provider: cloudapi.Provider, Sender: phoneID, ID: "wamid.in1",
		From: "+6281234567890", ContactName: "Siti", Type: "text", Text: "Halo, kak", At: at}
	if ev[0] != want {
		t.Fatalf("event = %+v", ev[0])
	}
	for name, mut := range map[string]func(*http.Request){
		"tampered": func(r *http.Request) { r.Header.Set(cloudapi.SignatureHeader, cloudapi.Sign("other", body)) },
		"missing":  func(r *http.Request) { r.Header.Del(cloudapi.SignatureHeader) },
		"prefix": func(r *http.Request) {
			r.Header.Set(cloudapi.SignatureHeader, strings.TrimPrefix(cloudapi.Sign(secret, body), "sha256="))
		},
	} {
		r := whatsapptest.WebhookRequest("/wh", secret, body)
		mut(r)
		if _, err := c.Parse(r, body); !errors.Is(err, whatsapp.ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	noSecret, _ := cloudapi.New(cloudapi.Config{PhoneNumberID: phoneID})
	if _, err := noSecret.Parse(r, body); !errors.Is(err, whatsapp.ErrSignature) {
		t.Fatalf("no app secret must reject: %v", err)
	}
}

func TestParseStatus(t *testing.T) {
	c, _ := newClient(t)
	body := whatsapptest.Status(phoneID, "wamid.out1", "failed", "6281234567890", 131026, time.Unix(1750030073, 0))
	ev, err := c.Parse(whatsapptest.WebhookRequest("/wh", secret, body), body)
	if err != nil || len(ev) != 1 {
		t.Fatalf("parse = %v, %v", ev, err)
	}
	e := ev[0]
	if e.Kind != whatsapp.EventStatus || e.Status != whatsapp.DeliveryFailed || e.ID != "wamid.out1" ||
		e.Recipient != "+6281234567890" || e.ErrorCode != "131026" || !strings.Contains(e.ErrorText, "fake failure") {
		t.Fatalf("status event = %+v", e)
	}
	bad := []byte(`{"object":"page","entry":[]}`)
	if _, err := c.Parse(whatsapptest.WebhookRequest("/wh", secret, bad), bad); err == nil || errors.Is(err, whatsapp.ErrSignature) {
		t.Fatalf("wrong object: %v", err)
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	if _, err := cloudapi.New(cloudapi.Config{}); err == nil {
		t.Fatal("missing phone number id accepted")
	}
	if _, err := cloudapi.New(cloudapi.Config{PhoneNumberID: "1", APIBase: "ftp://x"}); err == nil {
		t.Fatal("bad base accepted")
	}
}
