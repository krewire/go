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
}
