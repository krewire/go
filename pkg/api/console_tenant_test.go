package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/krewire/cloud/services/controlplane"
	kauth "github.com/krewire/krewire/pkg/auth"
)

// newDelegatedConsole returns a Cloud server in delegated mode whose Auth
// server knows three tokens: two users of Auth tenant "ten_acme" and one
// user without a tenant.
func newDelegatedConsole(t *testing.T) (*Server, controlplane.Store) {
	t.Helper()
	users := map[string]map[string]any{
		"Bearer tok_alice": {"sub": "usr_alice", "email": "alice@acme.test", "name": "Alice", "tenant_id": "ten_acme"},
		"Bearer tok_bob":   {"sub": "usr_bob", "email": "bob@acme.test", "name": "Bob", "tenant_id": "ten_acme"},
		"Bearer tok_solo":  {"sub": "usr_solo", "email": "solo@example.test", "name": "Solo"},
	}
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := users[r.Header.Get("Authorization")]; ok && r.URL.Path == "/api/userinfo" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(u)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(authSrv.Close)

	store := controlplane.NewMemoryStore()
	srv := NewServer(Config{Store: store, BaseDomain: "cloud.test", AuthClient: kauth.NewClient(authSrv.URL)})
	return srv, store
}

func loadConsole(t *testing.T, srv *Server, token string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "https://cloud.test/console", nil)
	req.AddCookie(&http.Cookie{Name: "krewire_session", Value: token})
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("console returned %d", w.Code)
	}
	return w.Body.String()
}

func TestConsole_DelegatedAuthMapsToStableTenant(t *testing.T) {
	srv, store := newDelegatedConsole(t)

	loadConsole(t, srv, "tok_alice")
	acme, err := store.GetOrCreateTenantByExternalID("auth:tenant:ten_acme", "unused", "free")
	if err != nil {
		t.Fatal(err)
	}
	if acme.Name != "Alice Workspace" {
		t.Fatalf("first console load should have created the mapped tenant, got %+v", acme)
	}
	if _, err := store.CreateProject(acme.ID, "Acme Shop", "acme-shop", "app", nil); err != nil {
		t.Fatal(err)
	}

	// Reloading, and a second user of the same Auth tenant, see the same tenant.
	for _, tok := range []string{"tok_alice", "tok_alice", "tok_bob"} {
		if body := loadConsole(t, srv, tok); !strings.Contains(body, "Acme Shop") {
			t.Fatalf("%s: console did not show the mapped tenant's project", tok)
		}
	}

	// A user without an Auth tenant gets a personal tenant, not Acme's.
	if body := loadConsole(t, srv, "tok_solo"); strings.Contains(body, "Acme Shop") {
		t.Fatal("user without an Auth tenant must not see another tenant's projects")
	}
	solo, _ := store.GetOrCreateTenantByExternalID("auth:user:usr_solo", "unused", "free")
	if solo.ID == acme.ID || solo.Name != "Solo Workspace" {
		t.Fatalf("unexpected personal tenant: %+v", solo)
	}
}
