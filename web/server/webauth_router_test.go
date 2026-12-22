package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/webauth"
)

// The native router satisfies webauth.Router, so the security module mounts
// its sign-in routes here without importing web.
var _ webauth.Router = (*Router)(nil)

func TestRouterMountsWebAuth(t *testing.T) {
	h := webauth.NewHandler(webauth.Config{
		BrandName:       "Krewire ID",
		UserStore:       identity.NewMemoryUserStore(),
		SessionStore:    identity.NewMemorySessionStore(),
		ResetTokenStore: identity.NewMemoryResetTokenStore(),
	})
	r := NewRouter()
	h.RegisterKrewire(r)
	for _, path := range []string{"/static/krewire.css", "/login"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
	}
}
