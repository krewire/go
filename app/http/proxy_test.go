package http_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fwhttp "pkg.krewire.com/go/app/http"
)

func TestKernelProxyGateway(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxied:" + r.URL.Path))
	}))
	defer upstream.Close()

	k := fwhttp.NewKernel(fwhttp.Options{AppName: "gw", Environment: "test"})
	if err := k.Proxy("/api/v1", upstream.URL); err != nil {
		t.Fatalf("Proxy: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	rec := httptest.NewRecorder()
	k.Router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "proxied:/users") {
		t.Fatalf("Proxy GET = (%d, %q), want (200, proxied:/users)", rec.Code, rec.Body.String())
	}
}
