package delegation_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/delegation"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/state/statetest"
)

type fixture struct {
	clock  *statetest.Clock
	ledger *audit.MemoryLedger
	users  *identity.MemoryUserStore
	human  *identity.User
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{clock: statetest.NewClock(), ledger: audit.NewMemoryLedger(), users: identity.NewMemoryUserStore()}
	f.human = &identity.User{TenantID: "tenant_a", Email: "dev@example.test", Name: "Dev", Roles: []string{"developer"}, Status: "active"}
	if err := f.users.CreateUser(context.Background(), f.human); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) service(t *testing.T, store delegation.Store) *delegation.Service {
	t.Helper()
	s, err := delegation.NewService(delegation.Config{Store: store, Audit: f.ledger, Users: f.users, Now: f.clock.Now, MaxTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *fixture) issue() delegation.IssueRequest {
	return delegation.IssueRequest{
		Delegator: f.human, ServiceID: "svc_krewire_cli", AgentID: "agt_coder", ApproverID: "usr_lead",
		TaskID: "task_42", RunID: "run_7", Scopes: []string{"tools:exec", "tools:fs:read"}, TTL: 30 * time.Minute,
	}
}

var execReq = delegation.Request{TenantID: "tenant_a", AgentID: "agt_coder", ServiceID: "svc_krewire_cli", Action: "exec", Resource: "tools", TargetID: "go test ./..."}

type storeKind struct {
	name string
	// open returns two handles on one store (two replicas) and a restart
	// function returning a fresh handle after the first is dropped.
	open func(t *testing.T) (a, b delegation.Store, restart func() delegation.Store)
}

func storeKinds() []storeKind {
	kinds := []storeKind{{"memory", func(*testing.T) (delegation.Store, delegation.Store, func() delegation.Store) {
		m := delegation.NewMemoryStore()
		return m, m, func() delegation.Store { return m }
	}}}
	for _, dbk := range statetest.SQLDatabases() {
		kinds = append(kinds, storeKind{dbk.Name, func(t *testing.T) (delegation.Store, delegation.Store, func() delegation.Store) {
			mk := func(reopen bool) delegation.Store {
				db := dbk.Reopen(t)
				if !reopen {
					db = dbk.Open(t)
				}
				s, err := delegation.NewSQLStore(db, dbk.Driver)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Migrate(context.Background()); err != nil {
					t.Fatal(err)
				}
				return s
			}
			a := mk(false)
			return a, mk(true), func() delegation.Store { return mk(true) }
		}})
	}
	return kinds
}

func TestDelegation_Lifecycle(t *testing.T) {
	ctx := context.Background()
	for _, k := range storeKinds() {
		t.Run(k.name, func(t *testing.T) {
			f := newFixture(t)
			storeA, storeB, restart := k.open(t)
			a, b := f.service(t, storeA), f.service(t, storeB)

			token, g, err := a.Issue(ctx, f.issue())
			if err != nil {
				t.Fatal(err)
			}
			if len(g.Principals()) != 3 || g.Principals()[2].Kind != delegation.KindAgent {
				t.Fatalf("principals: %+v", g.Principals())
			}

			// Survives restart and is honoured by another replica.
			if _, err := f.service(t, restart()).Authorize(ctx, token, execReq); err != nil {
				t.Fatalf("after restart: %v", err)
			}
			if _, err := b.Authorize(ctx, token, execReq); err != nil {
				t.Fatalf("replica B: %v", err)
			}

			denials := []struct {
				name string
				req  delegation.Request
				want error
			}{
				{"scope", delegation.Request{TenantID: "tenant_a", Action: "fs:write", Resource: "tools"}, delegation.ErrScopeDenied},
				{"tenant", delegation.Request{TenantID: "tenant_b", Action: "exec", Resource: "tools"}, delegation.ErrTenantMismatch},
				{"no tenant", delegation.Request{Action: "exec", Resource: "tools"}, delegation.ErrTenantMismatch},
				{"agent", delegation.Request{TenantID: "tenant_a", AgentID: "agt_other", Action: "exec", Resource: "tools"}, delegation.ErrPrincipalMismatch},
			}
			for _, d := range denials {
				if _, err := b.Authorize(ctx, token, d.req); !errors.Is(err, d.want) || !errors.Is(err, delegation.ErrDenied) {
					t.Fatalf("%s: got %v, want %v", d.name, err, d.want)
				}
			}
			if _, err := b.Authorize(ctx, "kwd_forged", execReq); !errors.Is(err, delegation.ErrNotFound) {
				t.Fatalf("forged token: %v", err)
			}

			// Revocation on A stops the next execution on B.
			if err := a.Revoke(ctx, g.ID, f.human.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := b.Authorize(ctx, token, execReq); !errors.Is(err, delegation.ErrRevoked) {
				t.Fatalf("revoked grant: %v", err)
			}

			// Expiry.
			token2, _, err := a.Issue(ctx, f.issue())
			if err != nil {
				t.Fatal(err)
			}
			f.clock.Advance(31 * time.Minute)
			if _, err := b.Authorize(ctx, token2, execReq); !errors.Is(err, delegation.ErrExpired) {
				t.Fatalf("expired grant: %v", err)
			}

			// Suspending the delegator stops agents acting for them.
			token3, _, err := a.Issue(ctx, f.issue())
			if err != nil {
				t.Fatal(err)
			}
			f.human.Status = "suspended"
			if err := f.users.UpdateUser(ctx, f.human); err != nil {
				t.Fatal(err)
			}
			if _, err := b.Authorize(ctx, token3, execReq); !errors.Is(err, delegation.ErrDelegatorInactive) {
				t.Fatalf("suspended delegator: %v", err)
			}
			if list, err := a.List(ctx, "tenant_a", f.human.ID); err != nil || len(list) != 3 {
				t.Fatalf("List = %d, %v", len(list), err)
			}
		})
	}
}

func TestDelegation_IssueIsBounded(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	s := f.service(t, delegation.NewMemoryStore())
	viewer := &identity.User{ID: "usr_viewer", TenantID: "tenant_a", Roles: []string{"viewer"}, Status: "active"}
	cases := map[string]func(r *delegation.IssueRequest){
		"wildcard scope":  func(r *delegation.IssueRequest) { r.Scopes = []string{"tools:*"} },
		"global wildcard": func(r *delegation.IssueRequest) { r.Scopes = []string{"*"} },
		"no scopes":       func(r *delegation.IssueRequest) { r.Scopes = nil },
		"ttl over max":    func(r *delegation.IssueRequest) { r.TTL = 2 * time.Hour },
		"no ttl":          func(r *delegation.IssueRequest) { r.TTL = 0 },
		"no agent":        func(r *delegation.IssueRequest) { r.AgentID = "" },
		"no service":      func(r *delegation.IssueRequest) { r.ServiceID = "" },
		"agent is human":  func(r *delegation.IssueRequest) { r.AgentID = f.human.ID },
		"not held":        func(r *delegation.IssueRequest) { r.Delegator = viewer },
		"other tenant":    func(r *delegation.IssueRequest) { r.TenantID = "tenant_b" },
		"anonymous":       func(r *delegation.IssueRequest) { r.Delegator = nil },
	}
	for name, mutate := range cases {
		r := f.issue()
		mutate(&r)
		if _, _, err := s.Issue(ctx, r); err == nil {
			t.Errorf("%s: issued", name)
		}
	}
	denied, _ := f.ledger.Query(ctx, audit.Filter{Action: "delegation.issue"})
	if len(denied) != len(cases) || denied[0].Status != audit.OutcomeDenied {
		t.Fatalf("denied issuances audited: %d", len(denied))
	}
}

// TestDelegation_AuditProvenance checks the human -> service -> agent ->
// action chain on the recorded events.
func TestDelegation_AuditProvenance(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	s := f.service(t, delegation.NewMemoryStore())
	token, g, err := s.Issue(ctx, f.issue())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authorize(ctx, token, execReq); err != nil {
		t.Fatal(err)
	}
	evs, _ := f.ledger.Query(ctx, audit.Filter{Action: "delegation.authorize"})
	if len(evs) != 1 {
		t.Fatalf("authorize events: %d", len(evs))
	}
	ev := evs[0]
	want := audit.Provenance{HumanID: f.human.ID, ServiceID: "svc_krewire_cli", AgentID: "agt_coder",
		ApproverID: "usr_lead", DelegationID: g.ID, TaskID: "task_42", RunID: "run_7"}
	if ev.Provenance == nil || *ev.Provenance != want || ev.ActorID != "agt_coder" || ev.TenantID != "tenant_a" ||
		ev.Resource != "tools" || ev.TargetID != "go test ./..." || ev.Status != audit.OutcomeSuccess ||
		ev.Source != delegation.AuditSource || ev.Metadata["permission"] != "tools:exec" {
		t.Fatalf("event: %+v provenance %+v", ev, ev.Provenance)
	}
	if _, err := f.ledger.Verify(ctx); err != nil {
		t.Fatal(err)
	}
}

type failingLedger struct{ audit.Ledger }

func (failingLedger) Record(context.Context, *audit.Event) error { return errors.New("disk full") }

type failingStore struct{ delegation.Store }

func (failingStore) GetByTokenHash(context.Context, string) (*delegation.Grant, error) {
	return nil, errors.New("connection refused")
}

// TestDelegation_FailsClosed refuses execution when the grant store or the
// audit ledger is unavailable.
func TestDelegation_FailsClosed(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	store := delegation.NewMemoryStore()
	token, _, err := f.service(t, store).Issue(ctx, f.issue())
	if err != nil {
		t.Fatal(err)
	}
	noAudit, _ := delegation.NewService(delegation.Config{Store: store, Audit: failingLedger{}, Now: f.clock.Now})
	if _, err := noAudit.Authorize(ctx, token, execReq); !errors.Is(err, delegation.ErrUnavailable) {
		t.Fatalf("audit outage: %v", err)
	}
	if _, _, err := noAudit.Issue(ctx, f.issue()); !errors.Is(err, delegation.ErrUnavailable) {
		t.Fatalf("issue during audit outage: %v", err)
	}
	down, _ := delegation.NewService(delegation.Config{Store: failingStore{store}, Audit: f.ledger, Now: f.clock.Now})
	if _, err := down.Authorize(ctx, token, execReq); !errors.Is(err, delegation.ErrUnavailable) {
		t.Fatalf("store outage: %v", err)
	}
	evs, _ := f.ledger.Query(ctx, audit.Filter{Action: "delegation.authorize", Limit: 1})
	if len(evs) != 1 || evs[0].Status != audit.OutcomeFailure {
		t.Fatalf("store outage not audited as failure: %+v", evs)
	}
}
