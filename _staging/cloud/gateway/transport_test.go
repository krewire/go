package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestNewUpstreamTransport_Defaults(t *testing.T) {
	tr := NewUpstreamTransport(0)

	if tr.MaxIdleConns != DefaultMaxIdleConns {
		t.Errorf("MaxIdleConns = %d, want %d", tr.MaxIdleConns, DefaultMaxIdleConns)
	}
	if tr.MaxIdleConnsPerHost != DefaultMaxIdleConnsPerHost {
		t.Errorf("MaxIdleConnsPerHost = %d, want %d", tr.MaxIdleConnsPerHost, DefaultMaxIdleConnsPerHost)
	}
	if tr.IdleConnTimeout != DefaultIdleConnTimeout {
		t.Errorf("IdleConnTimeout = %v, want %v", tr.IdleConnTimeout, DefaultIdleConnTimeout)
	}
	if tr.ResponseHeaderTimeout != DefaultResponseHeaderTimeout {
		t.Errorf("ResponseHeaderTimeout = %v, want %v", tr.ResponseHeaderTimeout, DefaultResponseHeaderTimeout)
	}
	if tr.DialContext == nil {
		t.Error("expected explicit DialContext for connection pooling")
	}

	custom := NewUpstreamTransport(2 * time.Second)
	if custom.ResponseHeaderTimeout != 2*time.Second {
		t.Errorf("custom ResponseHeaderTimeout = %v, want 2s", custom.ResponseHeaderTimeout)
	}
}

func TestRouter_UsesPooledUpstreamTransport(t *testing.T) {
	router := NewRouterWithOptions(RouterOptions{
		BaseDomain: "krewire.dev",
		RateLimit:  1000,
	})
	defer router.Close()

	if router.Transport() == nil {
		t.Fatal("expected router to own an upstream transport")
	}
	if router.Transport() == http.DefaultTransport {
		t.Fatal("router must not proxy through http.DefaultTransport")
	}
	if router.Transport().MaxIdleConnsPerHost != DefaultMaxIdleConnsPerHost {
		t.Errorf("MaxIdleConnsPerHost = %d, want %d",
			router.Transport().MaxIdleConnsPerHost, DefaultMaxIdleConnsPerHost)
	}

	router.Register("pooled.krewire.dev", 15000)
	router.mu.RLock()
	proxy := router.routes["pooled.krewire.dev"]
	router.mu.RUnlock()
	if proxy == nil {
		t.Fatal("expected registered proxy")
	}
	if proxy.Transport != router.Transport() {
		t.Error("expected registered proxy to reuse the router transport")
	}
}

func TestRouter_UpstreamResponseHeaderTimeout(t *testing.T) {
	release := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		_, _ = w.Write([]byte("late"))
	}))
	defer func() {
		close(release)
		backend.Close()
	}()

	var port int
	if _, err := fmt.Sscanf(backend.Listener.Addr().String(), "127.0.0.1:%d", &port); err != nil {
		t.Fatalf("parse backend port: %v", err)
	}

	router := NewRouterWithOptions(RouterOptions{
		BaseDomain:                    "krewire.dev",
		DisableRateLimit:              true,
		UpstreamResponseHeaderTimeout: 100 * time.Millisecond,
	})
	defer router.Close()
	router.Register("slow.krewire.dev", port)

	req := httptest.NewRequest("GET", "http://slow.krewire.dev/", nil)
	w := httptest.NewRecorder()

	start := time.Now()
	router.ServeHTTP(w, req)
	elapsed := time.Since(start)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 Bad Gateway after upstream timeout, got %d: %s", w.Code, w.Body.String())
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected proxy to stop waiting near the header timeout, took %v", elapsed)
	}
}

func TestRouter_ConnectionPoolReuse(t *testing.T) {
	var mu sync.Mutex
	seen := make(map[string]struct{})

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.RemoteAddr] = struct{}{}
		mu.Unlock()
		_, _ = w.Write([]byte("ok"))
	}))
	defer backend.Close()

	var port int
	if _, err := fmt.Sscanf(backend.Listener.Addr().String(), "127.0.0.1:%d", &port); err != nil {
		t.Fatalf("parse backend port: %v", err)
	}

	router := NewRouterWithOptions(RouterOptions{
		BaseDomain:       "krewire.dev",
		DisableRateLimit: true,
	})
	defer router.Close()
	router.Register("reuse.krewire.dev", port)

	for i := 0; i < 25; i++ {
		req := httptest.NewRequest("GET", "http://reuse.krewire.dev/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d: %s", i+1, w.Code, w.Body.String())
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 {
		t.Fatalf("expected all requests to reuse one upstream connection, saw %d distinct peers: %v", len(seen), seen)
	}
}
