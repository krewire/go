package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/app"
	"pkg.krewire.com/go/web/router"
)

type stubDomain struct {
	name       string
	registered bool
	booted     bool
}

func (d *stubDomain) Name() string { return d.name }

func (d *stubDomain) Register(a *app.Application) error {
	d.registered = true
	a.Bind("domain."+d.name, true)
	return nil
}

func (d *stubDomain) Boot(_ context.Context, _ *app.Application) error {
	d.booted = true
	return nil
}

func (d *stubDomain) Routes(r *router.Router) {
	r.Get("/"+d.name+"/ping", func(w http.ResponseWriter, _ *http.Request, _ router.Params) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong:" + d.name))
	})
}

func TestApplication_RegisterDomains(t *testing.T) {
	a := app.New(app.Config{Name: "domain-test"})
	dom := &stubDomain{name: "billing"}
	a.RegisterDomains(dom)

	if err := a.Boot(context.Background()); err != nil {
		t.Fatalf("Boot failed: %v", err)
	}
	if !dom.registered || !dom.booted {
		t.Fatalf("expected domain Register and Boot to run, got registered=%v booted=%v", dom.registered, dom.booted)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/billing/ping", nil)
	a.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "pong:billing" {
		t.Fatalf("expected 200 pong:billing, got %d %q", rec.Code, rec.Body.String())
	}
}
