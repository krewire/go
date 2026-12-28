package webhook_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"pkg.krewire.com/go/messaging/webhook"
)

func TestSignAndVerifySignature(t *testing.T) {
	now := time.Unix(1700000000, 0)
	payload := []byte(`{"id":"evt_1"}`)
	sig := webhook.Sign("top-secret", payload, now)

	if err := webhook.VerifySignature("top-secret", payload, sig, 5*time.Minute, now.Add(30*time.Second)); err != nil {
		t.Fatalf("VerifySignature valid: %v", err)
	}
	if err := webhook.VerifySignature("wrong-secret", payload, sig, 5*time.Minute, now); err == nil {
		t.Fatal("expected error for wrong secret")
	}
	if err := webhook.VerifySignature("top-secret", payload, sig, 5*time.Minute, now.Add(10*time.Minute)); err == nil {
		t.Fatal("expected error for stale timestamp")
	}
}

func TestDispatcherRetriesAndSigns(t *testing.T) {
	var attempts atomic.Int32
	var lastSig, lastEvent, lastID string
	var lastBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		lastSig = r.Header.Get(webhook.SignatureHeader)
		lastEvent = r.Header.Get(webhook.EventHeader)
		lastID = r.Header.Get(webhook.IDHeader)
		lastBody, _ = io.ReadAll(r.Body)
		if n < 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	d := webhook.NewDispatcher(webhook.Options{
		MaxRetries: 2,
		BaseDelay:  5 * time.Millisecond,
	})
	del := d.Send(context.Background(), webhook.Endpoint{
		URL:    srv.URL,
		Secret: "whsec_test",
	}, webhook.Event{
		ID:      "evt_42",
		Name:    "order.paid",
		Payload: map[string]any{"amount": 100},
	})
	if del.Err != nil || del.StatusCode != http.StatusOK || del.Attempts != 2 {
		t.Fatalf("unexpected delivery: %+v", del)
	}
	if lastEvent != "order.paid" || lastID != "evt_42" {
		t.Fatalf("unexpected headers: event=%q id=%q", lastEvent, lastID)
	}
	if err := webhook.VerifySignature("whsec_test", lastBody, lastSig, time.Minute, time.Now()); err != nil {
		t.Fatalf("VerifySignature on delivered body failed: %v", err)
	}
}

func TestDispatcherDoesNotRetry4xx(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	d := webhook.NewDispatcher(webhook.Options{MaxRetries: 3, BaseDelay: time.Millisecond})
	del := d.Send(context.Background(), webhook.Endpoint{URL: srv.URL}, webhook.Event{Name: "test", Payload: "x"})
	if del.Err == nil || del.Attempts != 1 || attempts.Load() != 1 {
		t.Fatalf("expected single attempt on 400, got delivery=%+v attempts=%d", del, attempts.Load())
	}
}
