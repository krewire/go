package krewire_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	krewire "pkg.krewire.com/go/app"
	"pkg.krewire.com/go/web/router"
)

type stubDomain struct {
	name       string
	registered bool
	booted     bool
}

func (d *stubDomain) Name() string { return d.name }

func (d *stubDomain) Register(app *krewire.Application) error {
	d.registered = true
	app.Bind("domain."+d.name, true)
	return nil
}

func (d *stubDomain) Boot(_ context.Context, _ *krewire.Application) error {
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
	app := krewire.New(krewire.Config{Name: "domain-test"})
	dom := &stubDomain{name: "billing"}
	app.RegisterDomains(dom)

	if err := app.Boot(context.Background()); err != nil {
		t.Fatalf("Boot failed: %v", err)
	}
	if !dom.registered || !dom.booted {
		t.Fatalf("expected domain Register and Boot to run, got registered=%v booted=%v", dom.registered, dom.booted)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/billing/ping", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "pong:billing" {
		t.Fatalf("expected 200 pong:billing, got %d %q", rec.Code, rec.Body.String())
	}
}
