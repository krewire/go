package middleware

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// serveThroughConfig runs the request through TrustProxyNetworks and captures what
// the wrapped handler saw from ClientIP and IsSecure.
func serveThroughConfig(remoteAddr string, networks []*net.IPNet, headers map[string]string) (ip string, secure bool) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, secure = ClientIP(r), IsSecure(r)
		w.WriteHeader(http.StatusOK)
	})

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remoteAddr
	for key, value := range headers {
		r.Header.Set(key, value)
	}

	TrustProxyNetworks(networks...)(next).ServeHTTP(httptest.NewRecorder(), r)
	return ip, secure
}

func serveThrough(t *testing.T, trusted bool, headers map[string]string) (ip string, secure bool) {
	t.Helper()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, secure = ClientIP(r), IsSecure(r)
		w.WriteHeader(http.StatusOK)
	})

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.5:1234"
	for key, value := range headers {
		r.Header.Set(key, value)
	}

	TrustProxy(trusted)(next).ServeHTTP(httptest.NewRecorder(), r)
	return ip, secure
}

func TestClientIP_Untrusted_IgnoresHeaders(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := ClientIP(r); got != "203.0.113.7" {
			t.Errorf("expected peer address, got %q", got)
		}
		if IsSecure(r) {
			t.Error("expected untrusted request without TLS to be insecure")
		}
	})

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "203.0.113.7:4444"
	r.Header.Set("X-Real-IP", "198.51.100.9")
	r.Header.Set("X-Forwarded-For", "198.51.100.9, 10.0.0.1")
	r.Header.Set("X-Forwarded-Proto", "https")
	next.ServeHTTP(httptest.NewRecorder(), r)
}

func TestClientIP_TrustedProxyHeaders(t *testing.T) {
	tests := []struct {
		name    string
		headers map[string]string
		wantIP  string
	}{
		{name: "x-real-ip", headers: map[string]string{"X-Real-IP": "198.51.100.9"}, wantIP: "198.51.100.9"},
		{name: "x-forwarded-for first entry", headers: map[string]string{"X-Forwarded-For": "198.51.100.9, 203.0.113.7"}, wantIP: "203.0.113.7"},
		{name: "no headers falls back to peer", wantIP: "10.0.0.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ip, _ := serveThrough(t, true, tt.headers)
			if ip != tt.wantIP {
				t.Errorf("expected ip %q, got %q", tt.wantIP, ip)
			}
		})
	}
}

func TestIsSecure_ForwardedProto(t *testing.T) {
	if _, got := serveThrough(t, true, map[string]string{"X-Forwarded-Proto": "https"}); !got {
		t.Error("expected trusted X-Forwarded-Proto=https to be secure")
	}
	if _, got := serveThrough(t, false, map[string]string{"X-Forwarded-Proto": "https"}); got {
		t.Error("expected untrusted X-Forwarded-Proto to be ignored")
	}
	if _, got := serveThrough(t, true, map[string]string{"X-Forwarded-Proto": "http"}); got {
		t.Error("expected plain http forwarded proto to be insecure")
	}
}

func TestClientIP_ExplicitCIDR_UntrustedPeerCannotSpoof(t *testing.T) {
	// Only 10.0.0.0/24 is trusted
	trustedCIDRs, err := ParseCIDRs("10.0.0.0/24")
	if err != nil {
		t.Fatalf("ParseCIDRs failed: %v", err)
	}

	headers := map[string]string{
		"X-Forwarded-For":   "1.1.1.1, 10.0.0.5",
		"X-Real-IP":         "1.1.1.1",
		"X-Forwarded-Proto": "https",
	}

	// Direct untrusted peer connects from 198.51.100.25
	ip, secure := serveThroughConfig("198.51.100.25:54321", trustedCIDRs, headers)
	if ip != "198.51.100.25" {
		t.Fatalf("expected direct peer IP 198.51.100.25, got %q", ip)
	}
	if secure {
		t.Fatalf("expected direct request from untrusted peer to be insecure")
	}
}

func TestClientIP_MultiHopTrustedAlgorithm(t *testing.T) {
	// Trusted networks: 10.0.0.0/8 and 172.16.0.0/12
	trustedCIDRs, err := ParseCIDRs("10.0.0.0/8", "172.16.0.0/12")
	if err != nil {
		t.Fatalf("ParseCIDRs failed: %v", err)
	}

	// Scenario 1: Client -> Proxy1 (172.16.0.2) -> Proxy2 (10.0.0.1) -> App
	headers := map[string]string{
		"X-Forwarded-For":   "203.0.113.195, 172.16.0.2",
		"X-Forwarded-Proto": "https",
	}
	ip, secure := serveThroughConfig("10.0.0.1:44321", trustedCIDRs, headers)
	if ip != "203.0.113.195" {
		t.Fatalf("expected original client 203.0.113.195, got %q", ip)
	}
	if !secure {
		t.Fatalf("expected secure=true for trusted proxy")
	}

	// Scenario 2: Attacker (198.51.100.77) spoofs 8.8.8.8 -> Proxy (10.0.0.1) -> App
	// Proxy appends 198.51.100.77 to X-Forwarded-For
	headersSpoofed := map[string]string{
		"X-Forwarded-For": "8.8.8.8, 198.51.100.77",
	}
	ip, _ = serveThroughConfig("10.0.0.1:44321", trustedCIDRs, headersSpoofed)
	if ip != "198.51.100.77" {
		t.Fatalf("expected attacker IP 198.51.100.77 (rightmost untrusted), got %q", ip)
	}

	// Scenario 3: All hops in chain are trusted
	headersAllTrusted := map[string]string{
		"X-Forwarded-For": "10.0.0.50, 10.0.0.51",
	}
	ip, _ = serveThroughConfig("10.0.0.1:44321", trustedCIDRs, headersAllTrusted)
	if ip != "10.0.0.50" {
		t.Fatalf("expected leftmost trusted hop 10.0.0.50, got %q", ip)
	}
}

func TestClientIP_MalformedAndPorts(t *testing.T) {
	trustedCIDRs, _ := ParseCIDRs("10.0.0.0/8")

	tests := []struct {
		name   string
		xff    string
		wantIP string
	}{
		{
			name:   "IP with port",
			xff:    "198.51.100.5:8080, 10.0.0.2",
			wantIP: "10.0.0.1", // invalid chain ignored, falls back to peer
		},
		{
			name:   "Garbage string",
			xff:    "invalid-ip-string, 10.0.0.2",
			wantIP: "10.0.0.1",
		},
		{
			name:   "Injection attempt",
			xff:    "198.51.100.5; drop table",
			wantIP: "10.0.0.1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ip, _ := serveThroughConfig("10.0.0.1:12345", trustedCIDRs, map[string]string{
				"X-Forwarded-For": tc.xff,
			})
			if ip != tc.wantIP {
				t.Fatalf("got %q, want %q", ip, tc.wantIP)
			}
		})
	}
}

func TestParseCIDRs(t *testing.T) {
	valid := []string{"127.0.0.1", "10.0.0.0/8", "::1", "2001:db8::/32"}
	nets, err := ParseCIDRs(valid...)
	if err != nil {
		t.Fatalf("ParseCIDRs unexpected error: %v", err)
	}
	if len(nets) != len(valid) {
		t.Fatalf("expected %d networks, got %d", len(valid), len(nets))
	}

	invalid := []string{"not-an-ip", "10.0.0.0/99", "256.256.256.256"}
	for _, bad := range invalid {
		if _, err := ParseCIDRs(bad); err == nil {
			t.Fatalf("expected error for %q, got nil", bad)
		}
	}
}
