package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/authz"
	"pkg.krewire.com/go/security/http"
)

// TestAuthorizeEquivalentAcrossSecAndWeb drives the same Authorizer through
// a sec.Policy stack (net/http mux) and a web.Policy stack (Router with
// route params) and requires identical statuses and decisions.
func TestAuthorizeEquivalentAcrossSecAndWeb(t *testing.T) {
	ev, err := authz.New(authz.Policy{Name: "p", Version: "1", Actions: []string{"read"}, Resources: []string{"project"},
		Rules: []authz.Rule{
			{ID: "own", Effect: authz.Allow, Actions: []string{"read"}, Resources: []string{"project"},
				Permissions: []string{authz.RequestPermission}, Conditions: []authz.Condition{authz.OwnerOrAssigned()}},
			{ID: "admin", Effect: authz.Allow, Actions: []string{"*"}, Resources: []string{"*"}, Roles: []string{"org_admin"}},
			{ID: "ops", Effect: authz.Allow, Actions: []string{"read"}, Resources: []string{"*"}, Roles: []string{"superadmin"}, CrossTenant: true},
		}})
	if err != nil {
		t.Fatal(err)
	}
	var decisions []authz.Decision
	a := &authz.Authorizer{Evaluator: ev, Audit: func(_ context.Context, d authz.Decision) { decisions = append(decisions, d) },
		Mapper: authz.Mapper{RolePermissions: map[string][]string{"member": {"project:read"}}, PlatformRoles: []string{"superadmin"}}}
	store := map[string]authz.Resource{
		"p1": {Type: "project", ID: "p1", TenantID: "t1", OwnerID: "alice"},
		"p2": {Type: "project", ID: "p2", TenantID: "t1", OwnerID: "bob", Assignees: []string{"alice"}},
		"p3": {Type: "project", ID: "p3", TenantID: "t1", OwnerID: "bob"},
		"x9": {Type: "project", ID: "x9", TenantID: "t2", OwnerID: "zed"},
	}
	lookup := func(id string) (authz.Resource, error) {
		if r, ok := store[id]; ok {
			return r, nil
		}
		return authz.Resource{}, errors.New("not found")
	}
	ids := map[string]*auth.Identity{
		"alice": {Subject: "alice", TenantID: "t1", Roles: []string{"member"}},
		"admin": {Subject: "carol", TenantID: "t1", Roles: []string{"org_admin"}},
		"ops":   {Subject: "root", TenantID: "platform", Roles: []string{"superadmin"}},
		"notnt": {Subject: "nobody", Roles: []string{"org_admin"}},
	}
	// identify stands in for a verifying authenticator (Auth session/JWT).
	identify := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id := ids[r.Header.Get("X-Test-Session")]; id != nil {
				r = r.WithContext(auth.WithIdentity(r.Context(), id))
			}
			next.ServeHTTP(w, r)
		})
	}
	ok := func(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

	secMux := http.NewServeMux()
	secGate := sec.Require(sec.Authenticated(), sec.Authorize(a, "read",
		func(r *http.Request) (authz.Resource, error) { return lookup(r.PathValue("id")) }, authz.ScopeFromPath("tenant")))
	secMux.Handle("GET /t/{tenant}/projects/{id}", identify(secGate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { ok(w) }))))

	router := NewRouter()
	g := router.Group("/t/{tenant}", Middleware(identify), Require(Authenticated(), Authorize(a, "read",
		func(r *Request) (authz.Resource, error) { return lookup(r.PathValue("id")) }, authz.ScopeFromPath("tenant"),
	)))
	g.Get("/projects/{id}", func(w http.ResponseWriter, _ *http.Request, _ Params) { ok(w) })

	cases := []struct {
		session, path string
		want          int
	}{
		{"", "/t/t1/projects/p1", http.StatusUnauthorized},
		{"forged", "/t/t1/projects/p1", http.StatusUnauthorized},
		{"alice", "/t/t1/projects/p1", http.StatusNoContent},
		{"alice", "/t/t1/projects/p2", http.StatusNoContent},
		{"alice", "/t/t1/projects/p3", http.StatusForbidden},
		{"alice", "/t/t1/projects/x9", http.StatusForbidden},
		{"alice", "/t/t1/projects/missing", http.StatusForbidden},
		{"admin", "/t/t1/projects/p3", http.StatusNoContent},
		{"admin", "/t/t2/projects/x9", http.StatusForbidden},
		{"ops", "/t/t2/projects/x9", http.StatusNoContent},
		{"ops", "/t/t1/projects/x9", http.StatusForbidden},
		{"notnt", "/t/t1/projects/p1", http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.session+c.path, func(t *testing.T) {
			decisions = nil
			codes := [2]int{}
			for i, h := range []http.Handler{secMux, router} {
				r := httptest.NewRequest(http.MethodGet, c.path, nil)
				r.Header.Set("X-Test-Session", c.session)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				codes[i] = w.Code
			}
			if codes[0] != c.want || codes[1] != c.want {
				t.Fatalf("sec = %d, web = %d, want %d", codes[0], codes[1], c.want)
			}
			if len(decisions) != 2 && c.session != "" && c.session != "forged" {
				t.Fatalf("expected one audited decision per stack, got %d", len(decisions))
			}
			if len(decisions) == 2 && (decisions[0].Reason != decisions[1].Reason || decisions[0].Rule != decisions[1].Rule) {
				t.Fatalf("divergent decisions: %+v vs %+v", decisions[0], decisions[1])
			}
		})
	}
}
