package resilience_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pkg.krewire.com/go/cloud/service/resilience"
	"pkg.krewire.com/go/web/server/gateway"
)

// TestCircuitBreakerSatisfiesGatewayBreaker runs the resilience circuit
// breaker inside the web API gateway's CircuitBreakerMiddleware, which only
// knows the gateway-owned Breaker interface.
func TestCircuitBreakerSatisfiesGatewayBreaker(t *testing.T) {
	cb := resilience.NewCircuitBreaker(resilience.CircuitBreakerConfig{
		Threshold: 2,
		Timeout:   100 * time.Millisecond,
	})
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer fail.Close()

	g := gateway.New(gateway.WithMiddleware("cb", gateway.CircuitBreakerMiddleware(cb)))
	g.AddRoute(gateway.Route{Path: "/fail", TargetURL: fail.URL, Middleware: []string{"cb"}})
	for i := 0; i < 2; i++ {
		g.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/fail", nil))
	}
	w := httptest.NewRecorder()
	g.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/fail", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 circuit breaker open, got %d", w.Code)
	}
}
