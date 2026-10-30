package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// serveThrough runs the request through TrustProxy(trusted) and captures what
// the wrapped handler saw from ClientIP and IsSecure.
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
	ip, secure := serveThrough(t, true, map[string]string{
		// Without the middleware the headers must be ignored; a bare request
		// always resolves to the transport peer address.
	})
	_ = ip
	_ = secure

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
		name     string
		headers  map[string]string
		wantIP   string
		wantHost string
	}{
		{name: "x-real-ip", headers: map[string]string{"X-Real-IP": "198.51.100.9"}, wantIP: "198.51.100.9"},
		{name: "x-forwarded-for first entry", headers: map[string]string{"X-Forwarded-For": "198.51.100.9, 203.0.113.7"}, wantIP: "198.51.100.9"},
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
