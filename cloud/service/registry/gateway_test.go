package registry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/cloud/service/registry"
	"pkg.krewire.com/go/web/server/gateway"
)

// TestMemoryRegistryDrivesGateway wires the registry implementation into the
// web API gateway. The gateway reads endpoints through the core discovery
// contract, so it never imports cloud; this test lives on the cloud side.
func TestMemoryRegistryDrivesGateway(t *testing.T) {
	hits := map[string]int{}
	newBackend := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits[name]++
			w.WriteHeader(http.StatusOK)
		}))
	}
	s1, s2 := newBackend("s1"), newBackend("s2")
	defer s1.Close()
	defer s2.Close()

	reg := registry.NewMemoryRegistry()
	ctx := context.Background()
	_ = reg.Register(ctx, registry.Service{ID: "s1", Name: "cluster", Address: s1.Listener.Addr().String()})
	_ = reg.Register(ctx, registry.Service{ID: "s2", Name: "cluster", Address: s2.Listener.Addr().String()})

	g := gateway.New(gateway.WithRegistry(reg))
	g.AddRoute(gateway.Route{Path: "/cluster", Service: "cluster"})
	for i := 0; i < 4; i++ {
		w := httptest.NewRecorder()
		g.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/cluster", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: status %d: %s", i, w.Code, w.Body.String())
		}
	}
	if hits["s1"] != 2 || hits["s2"] != 2 {
		t.Fatalf("round robin over registry endpoints: s1=%d s2=%d", hits["s1"], hits["s2"])
	}

	_ = reg.Deregister(ctx, "s1")
	_ = reg.Deregister(ctx, "s2")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/cluster", nil))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("no endpoints: status %d, want 502", w.Code)
	}
}
