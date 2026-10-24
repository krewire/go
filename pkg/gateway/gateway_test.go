package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouter_DynamicProxy(t *testing.T) {
	// Start 2 dummy backend servers
	ts1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "response from backend 1 (Host header: %s)", r.Header.Get("X-Forwarded-Host"))
	}))
	defer ts1.Close()

	ts2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "response from backend 2")
	}))
	defer ts2.Close()

	var port1, port2 int
	_, _ = fmt.Sscanf(ts1.Listener.Addr().String(), "127.0.0.1:%d", &port1)
	_, _ = fmt.Sscanf(ts2.Listener.Addr().String(), "127.0.0.1:%d", &port2)

	router := NewRouter("krewire.dev")
	router.Register("alpha.krewire.dev", port1)
	router.Register("custom.domain.com", port2)

	// 1. Request to alpha.krewire.dev
	req1 := httptest.NewRequest("GET", "http://alpha.krewire.dev/hello", nil)
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, req1)

	resp1 := w1.Result()
	body1, _ := io.ReadAll(resp1.Body)
	if resp1.StatusCode != http.StatusOK || string(body1) != "response from backend 1 (Host header: alpha.krewire.dev)" {
		t.Fatalf("unexpected response from route 1: %s (status %d)", string(body1), resp1.StatusCode)
	}

	// 2. Request to custom.domain.com
	req2 := httptest.NewRequest("GET", "http://custom.domain.com/", nil)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)

	resp2 := w2.Result()
	body2, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != http.StatusOK || string(body2) != "response from backend 2" {
		t.Fatalf("unexpected response from route 2: %s (status %d)", string(body2), resp2.StatusCode)
	}

	// 3. Unregistered host -> 404
	req3 := httptest.NewRequest("GET", "http://unknown.krewire.dev/", nil)
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, req3)

	resp3 := w3.Result()
	if resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp3.StatusCode)
	}
}
