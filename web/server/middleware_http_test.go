package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrustProxiesAndForceHTTPS(t *testing.T) {
	var gotIP, gotScheme string
	h := TrustProxies("10.0.0.0/8")(ForceHTTPS()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIP = ClientIPFrom(r.Context())
		gotScheme = SchemeFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	})))

	// Trusted proxy sending HTTPS headers
	req := httptest.NewRequest(http.MethodGet, "http://example.com/dashboard", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || gotIP != "203.0.113.9" || gotScheme != "https" {
		t.Fatalf("trusted = %d ip=%q scheme=%q", rec.Code, gotIP, gotScheme)
	}

	// Untrusted peer spoofing forwarded headers -> ignored & redirected to HTTPS
	req2 := httptest.NewRequest(http.MethodGet, "http://example.com/dashboard", nil)
	req2.RemoteAddr = "198.51.100.7:5555"
	req2.Header.Set("X-Forwarded-For", "1.2.3.4")
	req2.Header.Set("X-Forwarded-Proto", "https")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusPermanentRedirect || rec2.Header().Get("Location") != "https://example.com/dashboard" {
		t.Fatalf("untrusted = %d loc=%q", rec2.Code, rec2.Header().Get("Location"))
	}
}

func TestTrimStringsMethodOverrideAndMaintenance(t *testing.T) {
	var gotMethod, gotName, gotPass string
	h := TrimStrings()(MethodOverride()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotName = r.PostForm.Get("name")
		gotPass = r.PostForm.Get("password")
		w.WriteHeader(http.StatusOK)
	})))

	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader("_method=patch&name=+hello+&password=+sec+"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if gotMethod != http.MethodPatch || gotName != "hello" || gotPass != " sec " {
		t.Fatalf("method=%q name=%q pass=%q", gotMethod, gotName, gotPass)
	}

	// Maintenance mode
	down := true
	mh := MaintenanceMode(func() bool { return down }, WithMaintenanceSecret("op-secret"), WithMaintenanceRetryAfter(120))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	mh.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/data", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "120" {
		t.Fatalf("maint = %d retry=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	recBypass := httptest.NewRecorder()
	reqBypass := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	reqBypass.Header.Set("X-Maintenance-Secret", "op-secret")
	mh.ServeHTTP(recBypass, reqBypass)
	if recBypass.Code != http.StatusOK {
		t.Fatalf("maint bypass = %d, want 200", recBypass.Code)
	}
	recHealth := httptest.NewRecorder()
	mh.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("maint healthz = %d, want 200", recHealth.Code)
	}
}

func TestThrottleTerminableAndSignedURL(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var termStatus int
	h := Terminable(Throttle(2, time.Minute, WithThrottleClock(func() time.Time { return now })), func(_ *http.Request, status int) {
		termStatus = status
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
		if rec.Code != 200 || rec.Header().Get("X-RateLimit-Limit") != "2" {
			t.Fatalf("req %d = %d limit=%q", i, rec.Code, rec.Header().Get("X-RateLimit-Limit"))
		}
	}
	rec429 := httptest.NewRecorder()
	h.ServeHTTP(rec429, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec429.Code != http.StatusTooManyRequests || termStatus != http.StatusTooManyRequests {
		t.Fatalf("429 = %d term=%d", rec429.Code, termStatus)
	}

	// Signed URL & expiry
	signed, err := TemporarySignedURL("https://app.example.com/dl/1?fmt=pdf", "s3cr3t", now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	okReq := httptest.NewRequest(http.MethodGet, signed, nil)
	okReq.TLS = nil
	if !VerifySignedURL(okReq.WithContext(reqWithScheme(okReq, "https")), "s3cr3t", now) {
		t.Fatal("expected valid signed URL")
	}
	if VerifySignedURL(okReq.WithContext(reqWithScheme(okReq, "https")), "s3cr3t", now.Add(10*time.Minute)) {
		t.Fatal("expected expired signed URL to fail")
	}
	tampered := strings.Replace(signed, "fmt=pdf", "fmt=exe", 1)
	if VerifySignedURL(httptest.NewRequest(http.MethodGet, tampered, nil), "s3cr3t", now) {
		t.Fatal("expected tampered signed URL to fail")
	}
	recSig := httptest.NewRecorder()
	RequireSignedURL("s3cr3t")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(recSig, httptest.NewRequest(http.MethodGet, tampered, nil))
	if recSig.Code != http.StatusForbidden {
		t.Fatalf("RequireSignedURL tampered = %d, want 403", recSig.Code)
	}
}

func reqWithScheme(r *http.Request, scheme string) (ctx interface {
	Done() <-chan struct{}
	Err() error
	Deadline() (time.Time, bool)
	Value(any) any
}) {
	req := httptest.NewRequest(http.MethodGet, "http://example.com", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-Proto", scheme)
	var out interface {
		Done() <-chan struct{}
		Err() error
		Deadline() (time.Time, bool)
		Value(any) any
	} = r.Context()
	TrustProxies("127.0.0.1")(http.HandlerFunc(func(_ http.ResponseWriter, nr *http.Request) {
		out = nr.Context()
	})).ServeHTTP(httptest.NewRecorder(), req)
	return out
}
