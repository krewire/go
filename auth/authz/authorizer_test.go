package authz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/auth"
	"github.com/krewire/krewire/model"
)

func newAuthorizer(t *testing.T, log *[]Decision) *Authorizer {
	t.Helper()
	return &Authorizer{Evaluator: mustEvaluator(t), Mapper: catalog, Now: func() time.Time { return t0 },
		Audit: func(_ context.Context, d Decision) { *log = append(*log, d) }}
}

func identityCtx(id *auth.Identity) context.Context {
	return auth.WithIdentity(context.Background(), id)
}

func TestMapperReadsOnlyVerifiedTypedFields(t *testing.T) {
	id := &auth.Identity{Subject: "alice", Method: "session", TenantID: "t1", Roles: []string{"member", "bogus"},
		Claims: map[string]any{"tenant_id": "t2", "roles": []any{"superadmin"}, "platform": true}}
	p := catalog.FromIdentity(id)
	if p.TenantID != "t1" || p.Platform || p.HasRole("superadmin") || p.Kind != KindUser {
		t.Fatalf("mapper trusted untyped claims: %+v", p)
	}
	if !grants(p.Permissions, "update", "project") || grants(p.Permissions, "delete", "project") {
		t.Fatalf("catalog expansion wrong: %+v", p.Permissions)
	}
	if got := (Mapper{}).FromIdentity(&auth.Identity{Subject: "root", TenantID: "p", Roles: []string{"superadmin"}}); got.Platform {
		t.Fatal("platform authority must be opt-in through Mapper.PlatformRoles")
	}
	bad := Mapper{RolePermissions: map[string][]string{"r": {"", "x:", "ok:read"}}}.FromIdentity(&auth.Identity{Subject: "u", Roles: []string{"r"}})
	if len(bad.Permissions) != 1 {
		t.Fatalf("malformed catalog entries must grant nothing: %+v", bad.Permissions)
	}
	if p := catalog.FromIdentity(&auth.Identity{Roles: []string{"superadmin"}}); p.Authenticated() {
		t.Fatal("identity without subject must map to anonymous")
	}
}

// TestServiceLayerCannotBypassMiddleware covers operations invoked outside
// any HTTP route: without a bound principal every check fails closed.
func TestServiceLayerCannotBypassMiddleware(t *testing.T) {
	var log []Decision
	a := newAuthorizer(t, &log)
	err := a.Check(context.Background(), "read", project("p", "t1", "alice"))
	var de *DeniedError
	if !errors.Is(err, ErrDenied) || !errors.As(err, &de) || de.Decision.HTTPStatus() != http.StatusUnauthorized {
		t.Fatalf("err = %v, want unauthenticated denial", err)
	}
	ctx := identityCtx(&auth.Identity{Subject: "alice", TenantID: "t1", Roles: []string{"member"}})
	if err := a.Check(ctx, "read", project("p", "t1", "alice")); err != nil {
		t.Fatalf("owner read denied: %v", err)
	}
	if err := a.Check(ctx, "read", project("p", "t1", "alice"), InScope("t2")); !errors.Is(err, ErrDenied) {
		t.Fatal("scope mismatch allowed")
	}
	if len(log) != 3 || log[0].Reason != ReasonUnauthenticated || !log[1].Allowed() || log[2].Reason != ReasonScopeMismatch {
		t.Fatalf("audit log = %+v", log)
	}
	if (*Authorizer)(nil).Check(ctx, "read", project("p", "t1", "alice")) == nil {
		t.Fatal("nil authorizer allowed")
	}
	if (&Authorizer{Mapper: catalog}).Check(ctx, "read", project("p", "t1", "alice")) == nil {
		t.Fatal("authorizer without evaluator allowed")
	}
}

func TestWithPrincipalForAgentsAndJobs(t *testing.T) {
	var log []Decision
	a := newAuthorizer(t, &log)
	agent := agentFor(user("alice", "t1", "member"), t0.Add(time.Hour), "project:read")
	ctx := WithPrincipal(identityCtx(&auth.Identity{Subject: "alice", TenantID: "t1"}), agent)
	if err := a.Check(ctx, "read", project("p", "t1", "alice")); err != nil {
		t.Fatalf("delegated read denied: %v", err)
	}
	if err := a.Check(ctx, "update", project("p", "t1", "alice")); err == nil {
		t.Fatal("agent exceeded delegated scope")
	}
	if log[0].Subject != "agent-1" || log[0].OnBehalfOf != "alice" || log[0].Kind != KindAgent {
		t.Fatalf("audit lacks actor context: %+v", log[0])
	}
}

func TestDecideHTTPAndMiddleware(t *testing.T) {
	var log []Decision
	a := newAuthorizer(t, &log)
	store := map[string]Resource{"p-alice": project("p-alice", "t1", "alice"), "p-other": project("p-other", "t2", "zed")}
	resolved := 0
	resolve := func(r *http.Request) (Resource, error) {
		resolved++
		res, ok := store[r.PathValue("id")]
		if !ok {
			return Resource{}, errors.New("not found")
		}
		return res, nil
	}
	noContent := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux := http.NewServeMux()
	mux.Handle("GET /t/{tenant}/projects/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.Middleware("read", resolve, ScopeFromPath("tenant"))(noContent).ServeHTTP(w, r)
	}))
	serve := func(id *auth.Identity, path string, hdr map[string]string) int {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		if id != nil {
			r = r.WithContext(auth.WithIdentity(r.Context(), id))
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	alice := &auth.Identity{Subject: "alice", TenantID: "t1", Roles: []string{"member"}}
	forged := map[string]string{"X-Tenant-ID": "t2", "X-Roles": "superadmin", "X-User": "zed"}
	cases := []struct {
		name string
		id   *auth.Identity
		path string
		hdr  map[string]string
		want int
	}{
		{"owner", alice, "/t/t1/projects/p-alice", nil, http.StatusNoContent},
		{"anonymous", nil, "/t/t1/projects/p-alice", nil, http.StatusUnauthorized},
		{"anonymous with forged headers", nil, "/t/t2/projects/p-other?tenant_id=t2", forged, http.StatusUnauthorized},
		{"foreign id substitution", alice, "/t/t1/projects/p-other", nil, http.StatusForbidden},
		{"forged headers and query", alice, "/t/t2/projects/p-other?tenant_id=t2&role=superadmin", forged, http.StatusForbidden},
		{"unknown id", alice, "/t/t1/projects/nope", nil, http.StatusForbidden},
		{"route tenant forged to another tenant", alice, "/t/t2/projects/p-alice", nil, http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := serve(c.id, c.path, c.hdr); got != c.want {
				t.Fatalf("status = %d, want %d", got, c.want)
			}
		})
	}
	before := resolved
	serve(nil, "/t/t1/projects/p-alice", nil)
	if resolved != before {
		t.Fatal("resolver ran for an anonymous caller")
	}
	if last := log[len(log)-1]; last.Reason != ReasonUnauthenticated {
		t.Fatalf("anonymous audit = %+v", last)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(identityCtx(alice))
	if d := a.DecideHTTP(r, "read", resolve, ScopeFromPath("tenant")); d.Reason != ReasonScopeMismatch {
		t.Fatalf("missing route tenant decision = %+v", d)
	}
	d := a.DecideHTTP(r, "read", nil)
	if d.Reason != ReasonUnresolvedResource || d.Policy != "fixture@1" {
		t.Fatalf("nil resolver decision = %+v", d)
	}
}

// TestStaleSessionDenied runs the real Auth client middleware against an
// Auth server that rejects the session: authorization never sees a principal.
func TestStaleSessionDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer live" {
			_ = json.NewEncoder(w).Encode(auth.User{ID: "alice", TenantID: "t1", Roles: []string{"member"}})
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	var log []Decision
	a := newAuthorizer(t, &log)
	h := auth.RequireAuth(auth.NewClient(srv.URL, auth.WithCacheTTL(0)), "")(
		a.Middleware("read", func(*http.Request) (Resource, error) { return project("p", "t1", "alice"), nil })(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })))
	for token, want := range map[string]int{"live": http.StatusNoContent, "stale": http.StatusUnauthorized} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Tenant-ID", "t1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("token %s: status %d, want %d", token, w.Code, want)
		}
	}
}

func TestDecisionIsAuditSafe(t *testing.T) {
	e := mustEvaluator(t)
	res := project("p-1", "t1", "owner-secret-id", "assignee-secret-id")
	res.Attributes = map[string]string{"api_key": "sk-live-secret"}
	d := e.Evaluate(Request{Principal: user("alice", "t1", "member"), Action: "read", Resource: res, Time: t0})
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"owner-secret-id", "assignee-secret-id", "sk-live-secret", "api_key"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("decision JSON leaks %q: %s", leak, raw)
		}
	}
	ev := d.Evidence()
	if ev.Type != model.GateTypeSecurity || ev.Status != model.GateBlocked || ev.ExitCode != 1 || ev.EvidenceHash == "" || !ev.Required {
		t.Fatalf("deny evidence = %+v", ev)
	}
	allow := e.Evaluate(Request{Principal: user("alice", "t1", "member"), Action: "read", Resource: project("p", "t1", "alice"), Time: t0}).Evidence()
	if allow.Status != model.GatePassed || allow.ExitCode != 0 || !strings.Contains(allow.Output, "member-own") {
		t.Fatalf("allow evidence = %+v", allow)
	}
	if ok, _ := model.EvaluateTaskVerification([]model.VerificationEvidence{allow, ev}); ok {
		t.Fatal("a blocked authorization gate must fail task verification")
	}
}
