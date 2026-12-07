package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type mockCustomDomainValidator struct {
	allowed map[string]bool
}

func (m *mockCustomDomainValidator) IsDomainAllowed(ctx context.Context, host string) bool {
	return m.allowed[host]
}

func TestTLSManager_HTTPRedirectHandler(t *testing.T) {
	val := &mockCustomDomainValidator{
		allowed: map[string]bool{
			"custom.example.com": true,
			"tenant.org":         true,
		},
	}

	tm := NewTLSManager(TLSConfigOptions{
		BaseDomain:      "krewire.dev",
		CertDir:         t.TempDir(),
		DomainValidator: val,
	})

	handler := tm.HTTPRedirectHandler()

	tests := []struct {
		name           string
		host           string
		uri            string
		expectedStatus int
		expectedLoc    string
	}{
		{
			name:           "Valid root domain",
			host:           "krewire.dev",
			uri:            "/pricing",
			expectedStatus: http.StatusPermanentRedirect,
			expectedLoc:    "https://krewire.dev/pricing",
		},
		{
			name:           "Valid root domain with port",
			host:           "krewire.dev:80",
			uri:            "/login",
			expectedStatus: http.StatusPermanentRedirect,
			expectedLoc:    "https://krewire.dev/login",
		},
		{
			name:           "Valid tenant subdomain",
			host:           "my-app.krewire.dev",
			uri:            "/dashboard?tab=metrics",
			expectedStatus: http.StatusPermanentRedirect,
			expectedLoc:    "https://my-app.krewire.dev/dashboard?tab=metrics",
		},
		{
			name:           "Valid registered custom domain",
			host:           "custom.example.com",
			uri:            "/api/v1/health",
			expectedStatus: http.StatusPermanentRedirect,
			expectedLoc:    "https://custom.example.com/api/v1/health",
		},
		{
			name:           "Unregistered host falls back to canonical base domain",
			host:           "attacker.com",
			uri:            "/exploit",
			expectedStatus: http.StatusPermanentRedirect,
			expectedLoc:    "https://krewire.dev/exploit",
		},
		{
			name:           "Direct host header injection attempt does not leak into location",
			host:           "evil-phishing-site.xyz:8080",
			uri:            "/reset-password",
			expectedStatus: http.StatusPermanentRedirect,
			expectedLoc:    "https://krewire.dev/reset-password",
		},
		{
			name:           "Malformed host with userinfo rejected",
			host:           "user:pass@evil.com",
			uri:            "/",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Malformed host with control characters rejected",
			host:           "evil.com\r\nX-Injected: true",
			uri:            "/",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Malformed host with slash rejected",
			host:           "evil.com/path",
			uri:            "/",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Malformed host with trailing dot rejected",
			host:           "krewire.dev.",
			uri:            "/",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "IP literal host rejected",
			host:           "192.168.1.100",
			uri:            "/",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "IPv6 literal host rejected",
			host:           "[::1]",
			uri:            "/",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Malformed host with invalid port rejected",
			host:           "krewire.dev:abc",
			uri:            "/",
			expectedStatus: http.StatusBadRequest,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.uri, nil)
			req.Host = tc.host

			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)

			if w.Code != tc.expectedStatus {
				t.Fatalf("expected status %d, got %d (body: %s)", tc.expectedStatus, w.Code, w.Body.String())
			}

			if tc.expectedStatus == http.StatusPermanentRedirect {
				loc := w.Header().Get("Location")
				if loc != tc.expectedLoc {
					t.Fatalf("expected location %q, got %q", tc.expectedLoc, loc)
				}
			}
		})
	}
}

func TestTLSManager_ACMEChallengePassthrough(t *testing.T) {
	tm := NewTLSManager(TLSConfigOptions{
		BaseDomain: "krewire.dev",
		CertDir:    t.TempDir(),
	})

	handler := tm.HTTPRedirectHandler()

	req := httptest.NewRequest("GET", "/.well-known/acme-challenge/test-token", nil)
	req.Host = "random-unregistered.org"

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	// autocert HTTPHandler responds (typically 404 or challenge response) rather than redirecting to HTTPS
	if w.Code == http.StatusPermanentRedirect {
		t.Fatalf("expected ACME challenge to not be redirected to HTTPS, got redirect to %q", w.Header().Get("Location"))
	}
}
