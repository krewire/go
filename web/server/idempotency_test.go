package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestIdempotencyReplaysAndRejectsMismatch(t *testing.T) {
	var calls atomic.Int32
	mw := Idempotency()
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if n == 1 {
			_, _ = w.Write([]byte(`{"order_id":"ord_1"}`))
		} else {
			_, _ = w.Write([]byte(`{"order_id":"ord_2"}`))
		}
	}))

	// First request executes handler.
	req1 := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"total":100}`))
	req1.Header.Set(IdempotencyKeyHeader, "key-1")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusCreated || rec1.Body.String() != `{"order_id":"ord_1"}` {
		t.Fatalf("first response = (%d, %q)", rec1.Code, rec1.Body.String())
	}

	// Identical retry replays cached response without calling handler again.
	req2 := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"total":100}`))
	req2.Header.Set(IdempotencyKeyHeader, "key-1")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusCreated || rec2.Body.String() != `{"order_id":"ord_1"}` {
		t.Fatalf("replayed response = (%d, %q)", rec2.Code, rec2.Body.String())
	}
	if rec2.Header().Get(IdempotencyReplayedHeader) != "true" {
		t.Fatalf("expected %s=true", IdempotencyReplayedHeader)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler called %d times, want 1", calls.Load())
	}

	// Reusing key with different body returns 422 Unprocessable Entity.
	req3 := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(`{"total":999}`))
	req3.Header.Set(IdempotencyKeyHeader, "key-1")
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusUnprocessableEntity {
		t.Fatalf("mismatched retry code = %d, want 422", rec3.Code)
	}
}
