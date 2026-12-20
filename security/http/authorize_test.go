package sec

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/authz"
)

// TestAuthorizeComposesWithExistingGates verifies the resource gate slots
// into Require and PolicySet next to the unchanged role gates, and that a
// role gate passing never substitutes for the resource decision.
func TestAuthorizeComposesWithExistingGates(t *testing.T) {
	ev, err := authz.New(authz.Policy{Name: "p", Version: "1", Actions: []string{"read"}, Resources: []string{"doc"},
		Rules: []authz.Rule{{ID: "own", Effect: authz.Allow, Actions: []string{"read"}, Resources: []string{"doc"},
			Conditions: []authz.Condition{authz.Owner()}}}})
	if err != nil {
		t.Fatal(err)
	}
	a := &authz.Authorizer{Evaluator: ev}
	docs := map[string]authz.Resource{
		"mine":   {Type: "doc", ID: "mine", TenantID: "t1", OwnerID: "alice"},
		"theirs": {Type: "doc", ID: "theirs", TenantID: "t1", OwnerID: "bob"},
	}
	resolve := func(r *http.Request) (authz.Resource, error) {
		if d, ok := docs[r.PathValue("id")]; ok {
			return d, nil
		}
		return authz.Resource{}, errors.New("not found")
	}
	gates := PolicySet{"editor": WithRoles("editor"), "doc:read": Authorize(a, "read", resolve)}
	mux := http.NewServeMux()
	mux.Handle("GET /docs/{id}", gates.Require("editor", "doc:read")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	editor := &auth.Identity{Subject: "alice", TenantID: "t1", Roles: []string{"editor"}}
	cases := []struct {
		name string
		id   *auth.Identity
		path string
		want int
	}{
		{"anonymous", nil, "/docs/mine", http.StatusUnauthorized},
		{"no role", &auth.Identity{Subject: "alice", TenantID: "t1"}, "/docs/mine", http.StatusForbidden},
		{"role and owner", editor, "/docs/mine", http.StatusNoContent},
		{"role without ownership", editor, "/docs/theirs", http.StatusForbidden},
		{"role, missing resource", editor, "/docs/none", http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, c.path, nil)
			if c.id != nil {
				r = r.WithContext(auth.WithIdentity(r.Context(), c.id))
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != c.want {
				t.Fatalf("status = %d, want %d", w.Code, c.want)
			}
		})
	}
	if err := Authorize(nil, "read", resolve)(httptest.NewRequest(http.MethodGet, "/", nil)); err == nil {
		t.Fatal("nil authorizer allowed")
	}
}
