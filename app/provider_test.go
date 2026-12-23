package krewire_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	app "pkg.krewire.com/go/app"
	"pkg.krewire.com/go/web/router"
)

func TestAppProvider_RegisterBootAndRoutes(t *testing.T) {
	a := app.New(app.Config{Name: "provider-demo", Environment: "testing"})

	var order []string
	a.Use(app.AppProvider{
		ProviderName: "custom-app",
		OnRegister: func(ap *app.Application) error {
			order = append(order, "register")
			ap.Bind("greeting", "hello")
			return nil
		},
		Routes: []func(r *router.Router){
			func(r *router.Router) {
				r.Get("/api/ping", func(w http.ResponseWriter, _ *http.Request, _ router.Params) {
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"ok":true}`))
				})
			},
		},
		OnBoot: func(_ context.Context, _ *app.Application) error {
			order = append(order, "boot")
			return nil
		},
	})

	if err := a.Boot(context.Background()); err != nil {
		t.Fatalf("Boot failed: %v", err)
	}
	if len(order) != 2 || order[0] != "register" || order[1] != "boot" {
		t.Fatalf("unexpected lifecycle order: %v", order)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/ping got %d, want 200", rec.Code)
	}
}
