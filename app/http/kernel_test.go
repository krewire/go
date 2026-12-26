package http_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fwhttp "pkg.krewire.com/go/app/http"
	"pkg.krewire.com/go/web/router"
)

func TestKernelProbesSecurityCORSAndPanicRecovery(t *testing.T) {
	k := fwhttp.NewKernel(fwhttp.Options{
		AppName:     "test-svc",
		Environment: "test",
		HealthPath:  "/healthz",
		ReadyPath:   "/readyz",
		MetricsPath: "/metrics",
		CORSOrigins: []string{"https://krewire.com"},
	})
	k.Health.MarkStarted()

	k.Router.Get("/panic", func(http.ResponseWriter, *http.Request, router.Params) {
		panic("boom")
	})

	// Healthcheck + SecurityHeaders + RequestID
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Origin", "https://krewire.com")
	rec := httptest.NewRecorder()
	k.Router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatal("expected X-Request-Id header")
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://krewire.com" {
		t.Fatalf("CORS header = %q, want https://krewire.com", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// Panic recovery
	panicReq := httptest.NewRequest(http.MethodGet, "/panic", nil)
	panicRec := httptest.NewRecorder()
	k.Router.ServeHTTP(panicRec, panicReq)
	if panicRec.Code != http.StatusInternalServerError {
		t.Fatalf("/panic status = %d, want 500", panicRec.Code)
	}
	if !strings.Contains(panicRec.Body.String(), "internal server error") {
		t.Fatalf("unexpected panic body: %s", panicRec.Body.String())
	}

	// 405 Method Not Allowed with Allow header (Authorization skips CSRF check)
	mnaReq := httptest.NewRequest(http.MethodDelete, "/panic", nil)
	mnaReq.Header.Set("Authorization", "Bearer test")
	mnaRec := httptest.NewRecorder()
	k.Router.ServeHTTP(mnaRec, mnaReq)
	if mnaRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /panic status = %d, want 405", mnaRec.Code)
	}
	if allow := mnaRec.Header().Get("Allow"); allow != "GET, HEAD" {
		t.Fatalf("Allow = %q, want GET, HEAD", allow)
	}

	// Pre-registered middleware group alias ("api")
	k.Router.WithMiddleware("api").GET("/api/ping").Name("api.ping").Handle(func(w http.ResponseWriter, _ *http.Request, _ router.Params) {
		w.WriteHeader(http.StatusOK)
	})
	apiRec := httptest.NewRecorder()
	k.Router.ServeHTTP(apiRec, httptest.NewRequest(http.MethodGet, "/api/ping", nil))
	if apiRec.Code != http.StatusOK || !strings.Contains(apiRec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("GET /api/ping = %d cc=%q", apiRec.Code, apiRec.Header().Get("Cache-Control"))
	}
}
