package gateway

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouter_DynamicProxyAndSecurityHeaders(t *testing.T) {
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

	router := NewRouterWithOptions(RouterOptions{
		BaseDomain: "krewire.dev",
	})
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

	// Verify ADR-D1F3N Security Headers
	if w1.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("expected X-Content-Type-Options: nosniff, got %q", w1.Header().Get("X-Content-Type-Options"))
	}
	if w1.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Errorf("expected X-Frame-Options: SAMEORIGIN, got %q", w1.Header().Get("X-Frame-Options"))
	}
	if w1.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Errorf("expected Referrer-Policy: strict-origin-when-cross-origin, got %q", w1.Header().Get("Referrer-Policy"))
	}

	// 2. Request with HTTPS forwarded proto -> HSTS present
	req1TLS := httptest.NewRequest("GET", "http://alpha.krewire.dev/secure", nil)
	req1TLS.Header.Set("X-Forwarded-Proto", "https")
	w1TLS := httptest.NewRecorder()
	router.ServeHTTP(w1TLS, req1TLS)
	if !strings.Contains(w1TLS.Header().Get("Strict-Transport-Security"), "max-age=") {
		t.Errorf("expected HSTS header on HTTPS request, got %q", w1TLS.Header().Get("Strict-Transport-Security"))
	}

	// 3. Request to custom.domain.com
	req2 := httptest.NewRequest("GET", "http://custom.domain.com/", nil)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)

	resp2 := w2.Result()
	body2, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != http.StatusOK || string(body2) != "response from backend 2" {
		t.Fatalf("unexpected response from route 2: %s (status %d)", string(body2), resp2.StatusCode)
	}

	// 4. Unregistered host -> 404
	req3 := httptest.NewRequest("GET", "http://unknown.krewire.dev/", nil)
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, req3)

	resp3 := w3.Result()
	if resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp3.StatusCode)
	}
}

func TestRouter_RateLimiting(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer backend.Close()

	var port int
	_, _ = fmt.Sscanf(backend.Listener.Addr().String(), "127.0.0.1:%d", &port)

	// Router with low rate limit: 2 req/s with burst of 2
	router := NewRouterWithOptions(RouterOptions{
		BaseDomain: "krewire.dev",
		RateLimit:  2,
		RateBurst:  2,
	})
	router.Register("rate.krewire.dev", port)

	// Request 1 and 2 within burst limit -> 200 OK
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("GET", "http://rate.krewire.dev/", nil)
		req.RemoteAddr = "203.0.113.10:1234"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d expected 200 OK, got %d", i+1, w.Code)
		}
	}

	// Request 3 exceeds burst limit -> 429 Too Many Requests
	req3 := httptest.NewRequest("GET", "http://rate.krewire.dev/", nil)
	req3.RemoteAddr = "203.0.113.10:1234"
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, req3)
	if w3.Code != http.StatusTooManyRequests {
		t.Fatalf("request 3 expected 429 Too Many Requests, got %d", w3.Code)
	}
	if w3.Header().Get("Retry-After") == "" {
		t.Errorf("expected Retry-After header on 429 response")
	}
}

func TestRateLimit_PreventIPSpoofingAndTrustedProxy(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer backend.Close()

	var port int
	_, _ = fmt.Sscanf(backend.Listener.Addr().String(), "127.0.0.1:%d", &port)

	// Router with trusted proxy config and strict 2 req burst
	router := NewRouterWithOptions(RouterOptions{
		BaseDomain:     "krewire.dev",
		RateLimit:      2,
		RateBurst:      2,
		TrustedProxies: []string{"10.0.0.0/8", "127.0.0.1/32"},
	})
	router.Register("spoof.krewire.dev", port)

	// 1. Untrusted peer sends spoofed X-Forwarded-For headers with different IPs each request
	untrustedPeer := "198.51.100.55:4321"
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("GET", "http://spoof.krewire.dev/", nil)
		req.RemoteAddr = untrustedPeer
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("1.1.1.%d", i+1))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d expected 200 OK, got %d", i+1, w.Code)
		}
	}

	// 3rd request from same untrusted peer with another fake XFF -> MUST be blocked (429)
	reqSpoof := httptest.NewRequest("GET", "http://spoof.krewire.dev/", nil)
	reqSpoof.RemoteAddr = untrustedPeer
	reqSpoof.Header.Set("X-Forwarded-For", "9.9.9.9")
	wSpoof := httptest.NewRecorder()
	router.ServeHTTP(wSpoof, reqSpoof)
	if wSpoof.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests for untrusted client attempting XFF spoofing, got %d", wSpoof.Code)
	}

	// 2. Verified trusted proxy hop extraction
	trustedPeer := "10.0.1.10:443"
	reqTrusted := httptest.NewRequest("GET", "http://spoof.krewire.dev/", nil)
	reqTrusted.RemoteAddr = trustedPeer
	reqTrusted.Header.Set("X-Forwarded-For", "203.0.113.88, 10.0.2.1")
	clientIP := router.rateLimiter.ExtractIP(reqTrusted)
	if clientIP != "203.0.113.88" {
		t.Errorf("expected extracted client IP '203.0.113.88', got %q", clientIP)
	}
}

func TestRouter_HostPolicyAndACME(t *testing.T) {
	router := NewRouterWithOptions(RouterOptions{
		BaseDomain: "krewire.dev",
		CertDir:    t.TempDir(),
	})
	router.Register("active-custom.com", 15000)

	tm := router.TLSManager()
	if tm == nil {
		t.Fatal("expected non-nil TLSManager")
	}

	ctx := context.Background()

	// 1. Root domain -> Allowed
	if err := tm.HostPolicy(ctx, "krewire.dev"); err != nil {
		t.Errorf("expected krewire.dev allowed, got %v", err)
	}

	// 2. Wildcard/subdomain -> Allowed
	if err := tm.HostPolicy(ctx, "my-app.krewire.dev"); err != nil {
		t.Errorf("expected my-app.krewire.dev allowed, got %v", err)
	}

	// 3. Registered custom domain -> Allowed
	if err := tm.HostPolicy(ctx, "active-custom.com"); err != nil {
		t.Errorf("expected active-custom.com allowed, got %v", err)
	}

	// 4. Unregistered external domain -> Rejected (prevents unauthorized TLS issuance)
	if err := tm.HostPolicy(ctx, "attacker-domain.xyz"); err == nil {
		t.Errorf("expected attacker-domain.xyz to be rejected")
	}

	// 5. Port 80 HTTP-to-HTTPS redirect handler
	redirectHandler := router.HTTPRedirectHandler()

	// Normal request -> Redirects to HTTPS
	req := httptest.NewRequest("GET", "http://my-app.krewire.dev/pricing?plan=pro", nil)
	w := httptest.NewRecorder()
	redirectHandler.ServeHTTP(w, req)
	if w.Code != http.StatusPermanentRedirect {
		t.Errorf("expected 308 Permanent Redirect, got %d", w.Code)
	}
	loc := w.Header().Get("Location")
	if loc != "https://my-app.krewire.dev/pricing?plan=pro" {
		t.Errorf("expected location 'https://my-app.krewire.dev/pricing?plan=pro', got %q", loc)
	}

	// ACME HTTP-01 challenge path -> Handled by autocert
	acmeReq := httptest.NewRequest("GET", "http://my-app.krewire.dev/.well-known/acme-challenge/token123", nil)
	acmeW := httptest.NewRecorder()
	redirectHandler.ServeHTTP(acmeW, acmeReq)
	// Autocert responds (usually 404 for non-existent token in unit test, but does NOT redirect to HTTPS)
	if acmeW.Code == http.StatusPermanentRedirect {
		t.Errorf("ACME challenge must not redirect to HTTPS")
	}
}

func TestRouter_WebSocketForwarding(t *testing.T) {
	// Start an echo TCP server simulating an upgraded WebSocket server
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer l.Close()

	port := l.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				reader := bufio.NewReader(c)
				// Read HTTP upgrade request
				for {
					line, err := reader.ReadString('\n')
					if err != nil || line == "\r\n" {
						break
					}
				}
				// Send 101 Switching Protocols
				_, _ = c.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"))
				// Echo payload back
				_, _ = io.Copy(c, reader)
			}(conn)
		}
	}()

	router := NewRouterWithOptions(RouterOptions{
		BaseDomain: "krewire.dev",
	})
	router.Register("ws.krewire.dev", port)

	ts := httptest.NewServer(router)
	defer ts.Close()

	// Connect to test server with HTTP upgrade
	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to dial gateway: %v", err)
	}
	defer conn.Close()

	// Send WebSocket upgrade request
	req := "GET /ws HTTP/1.1\r\n" +
		"Host: ws.krewire.dev\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"

	_, _ = conn.Write([]byte(req))

	reader := bufio.NewReader(conn)
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("failed to read response: %v", err)
	}

	if !strings.Contains(statusLine, "101") {
		t.Fatalf("expected 101 Switching Protocols, got %q", statusLine)
	}

	// Read remaining headers
	for {
		line, err := reader.ReadString('\n')
		if err != nil || line == "\r\n" {
			break
		}
	}

	// Send message through upgraded tunnel and verify echo
	msg := "hello websocket"
	_, _ = conn.Write([]byte(msg))

	buf := make([]byte, len(msg))
	_, err = io.ReadFull(reader, buf)
	if err != nil {
		t.Fatalf("failed to read echoed payload: %v", err)
	}

	if string(buf) != msg {
		t.Errorf("expected echoed message %q, got %q", msg, string(buf))
	}
}
