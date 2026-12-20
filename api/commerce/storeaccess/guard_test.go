package storeaccess

import (
	"context"
	"net/http"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/authz"
)

var ctx = context.Background()

// TestCrossStoreSuite: an owner of store A (and of nothing else) gets 404
// for every resource × action of store B (same tenant) and store C (other
// tenant), single records and list endpoints alike, and ListScope refuses.
func TestCrossStoreSuite(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "alice", RoleOwner), member(storeB, "bob", RoleOwner), member(storeC, "carol", RoleOwner))
	alice := userP("alice", "ten_1")
	for _, other := range []Store{storeB, storeC} {
		for _, res := range Resources {
			for _, act := range Actions {
				for _, id := range []string{"", "rec-9"} {
					d := e.g.Decide(ctx, alice, act, on(other, res, id))
					if d.Allowed() || d.HTTPStatus() != http.StatusNotFound {
						t.Errorf("%s %s %s id=%q: status %d (%s), want 404", other.ID, res, act, id, d.HTTPStatus(), d.Reason)
					}
				}
			}
			if _, err := e.g.ListScope(ctx, alice, res, other); err == nil {
				t.Errorf("ListScope(%s, %s) allowed", other.ID, res)
			}
		}
	}
	// the same owner keeps full access to its own store
	if s, err := e.g.ListScope(ctx, alice, ResOrders, storeA); err != nil || s != (Scope{StoreID: "st_a", TenantID: "ten_1"}) {
		t.Fatalf("own ListScope = %+v, %v", s, err)
	}
}

// TestCrossTenantData: a membership row pointing at another tenant, or a
// principal bound to another tenant, never yields access.
func TestCrossTenantData(t *testing.T) {
	e := newEnv(t)
	bad := member(storeC, "mallory", RoleOwner)
	bad.TenantID = "ten_1" // corrupt row: says ten_1, store lives in ten_2
	e.seed(bad, member(storeA, "eve", RoleOwner))
	if d := e.g.Decide(ctx, userP("mallory", "ten_1"), ActRead, on(storeC, ResOrders, "o1")); d.Allowed() || d.HTTPStatus() != 404 {
		t.Fatalf("tenant-mismatched membership allowed: %+v", d)
	}
	// eve's principal is bound to ten_2 although her membership is in ten_1
	d := e.g.Decide(ctx, userP("eve", "ten_2"), ActRead, on(storeA, ResOrders, "o1"))
	if d.Allowed() || d.Reason != authz.ReasonCrossTenant || d.HTTPStatus() != 404 {
		t.Fatalf("cross-tenant principal: %+v", d)
	}
}

// TestRecordStoreIDOR: a record of store B addressed under store A's route
// is denied when the route store is asserted with InStore.
func TestRecordStoreIDOR(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "alice", RoleOwner), member(storeB, "alice", RoleCS))
	d := e.g.Decide(ctx, userP("alice", "ten_1"), ActUpdate, on(storeB, ResProducts, "p1"), InStore(storeA.ID))
	if d.Allowed() || d.Reason != authz.ReasonScopeMismatch || d.HTTPStatus() != 404 {
		t.Fatalf("IDOR: %+v", d)
	}
	// without the route mismatch the record's own store decides: cs cannot update products
	if d := e.g.Decide(ctx, userP("alice", "ten_1"), ActUpdate, on(storeB, ResProducts, "p1"), InStore(storeB.ID)); d.Allowed() || d.HTTPStatus() != 403 {
		t.Fatalf("cs product update: %+v", d)
	}
}

func TestFilterAndStores(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "alice", RoleCS), member(storeB, "alice", RoleOwner),
		Membership{StoreID: "st_x", TenantID: "ten_1", UserID: "alice", Role: RoleOwner, Status: StatusInvited},
		member(storeC, "alice", RoleOwner)) // other tenant: not listed for a ten_1 principal
	type order struct {
		id string
		s  Store
	}
	rows := []order{{"1", storeA}, {"2", storeB}, {"3", storeC}, {"4", Store{ID: "st_a", TenantID: "ten_2"}}}
	s, err := e.g.ListScope(ctx, userP("alice", "ten_1"), ResOrders, storeA)
	if err != nil {
		t.Fatal(err)
	}
	got := Filter(s, rows, func(o order) Store { return o.s })
	if len(got) != 1 || got[0].id != "1" {
		t.Fatalf("Filter = %+v", got)
	}
	if Filter(Scope{}, rows, func(o order) Store { return o.s }) != nil {
		t.Fatal("zero scope must return nothing")
	}
	ms, err := e.g.Stores(ctx, userP("alice", "ten_1"))
	if err != nil || len(ms) != 2 || ms[0].StoreID != "st_a" || ms[1].StoreID != "st_b" {
		t.Fatalf("Stores = %+v, %v", ms, err)
	}
}

// TestRemovalRevokesOnNextRequest: no grant is cached; the next decision
// after a removal or demotion reflects the change.
func TestRemovalRevokesOnNextRequest(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "owner", RoleOwner), member(storeA, "sam", RoleManager))
	sam := userP("sam", "ten_1")
	if err := e.g.Check(ctx, sam, ActList, on(storeA, ResOrders, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ChangeRole(ctx, userP("owner", "ten_1"), storeA, "sam", RoleFinanceViewer, "scope down"); err != nil {
		t.Fatal(err)
	}
	if d := e.g.Decide(ctx, sam, ActUpdate, on(storeA, ResOrders, "o1")); d.Allowed() {
		t.Fatal("demotion not effective on next request")
	}
	if err := e.svc.Remove(ctx, userP("owner", "ten_1"), storeA, "sam", "left company"); err != nil {
		t.Fatal(err)
	}
	if d := e.g.Decide(ctx, sam, ActList, on(storeA, ResOrders, "")); d.Allowed() || d.HTTPStatus() != 404 {
		t.Fatalf("removal not effective on next request: %+v", d)
	}
}

func TestInvitedIsNotActive(t *testing.T) {
	e := newEnv(t)
	e.seed(Membership{StoreID: "st_a", TenantID: "ten_1", UserID: "ivy", Role: RoleOwner, Status: StatusInvited, ExpiresAt: t0.Add(time.Hour)})
	if d := e.g.Decide(ctx, userP("ivy", "ten_1"), ActRead, on(storeA, ResOrders, "")); d.Allowed() {
		t.Fatal("invited membership grants access")
	}
}

func TestUnauthenticatedAndService(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "svc", RoleOwner))
	if d := e.g.Decide(ctx, authz.Principal{}, ActList, on(storeA, ResOrders, "")); d.HTTPStatus() != 401 {
		t.Fatalf("anonymous: %d", d.HTTPStatus())
	}
	p := userP("svc", "ten_1")
	p.Kind = authz.KindService
	if d := e.g.Decide(ctx, p, ActList, on(storeA, ResOrders, "")); d.Allowed() {
		t.Fatal("service principal used a human membership")
	}
	if d := e.g.Decide(ctx, userP("svc", "ten_1"), ActList, on(Store{ID: "st_a"}, ResOrders, "")); d.Reason != authz.ReasonIncompleteResource {
		t.Fatalf("store without tenant: %s", d.Reason)
	}
}

// TestPlatformNeedsExplicitSupport: platform authority alone never reaches a
// store; an active SupportGrant gives audited read-only access until it
// expires or is closed.
func TestPlatformNeedsExplicitSupport(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeC, "carol", RoleOwner))
	op := platformP("op-1", "ten_ops")
	if d := e.g.Decide(ctx, op, ActRead, on(storeC, ResOrders, "o1")); d.Allowed() || d.HTTPStatus() != 404 {
		t.Fatalf("implicit platform access: %+v", d)
	}
	// a tenant role string named like a platform role is not platform authority
	fake := userP("op-2", "ten_ops")
	fake.Roles = []string{"superadmin"}
	if _, err := e.svc.OpenSupport(ctx, fake, storeC, "ticket 1", time.Hour); DenialCode(err) != DenyNotPlatform {
		t.Fatalf("non-platform support open: %v", err)
	}
	g, err := e.svc.OpenSupport(ctx, op, storeC, "ticket 42: order stuck", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	d := e.g.Decide(ctx, op, ActRead, on(storeC, ResOrders, "o1"))
	if !d.Allowed() || d.Access != AccessSupport || !d.CrossTenant || d.Support != g.ID {
		t.Fatalf("support read: %+v", d)
	}
	for _, act := range []string{ActCreate, ActUpdate, ActDelete, ActExport} {
		if d := e.g.Decide(ctx, op, act, on(storeC, ResOrders, "o1")); d.Allowed() || d.HTTPStatus() != 403 {
			t.Errorf("support %s allowed: %+v", act, d)
		}
	}
	// the grant is per store
	if d := e.g.Decide(ctx, op, ActRead, on(storeA, ResOrders, "o1")); d.Allowed() {
		t.Fatal("support grant leaked to another store")
	}
	acc := e.eventsOf(EventSupportAccess)
	if len(acc) != 5 || acc[0].Outcome != OutcomeSuccess || acc[1].Outcome != OutcomeDenied || acc[0].SupportGrant != g.ID ||
		acc[0].TenantID != "ten_2" || acc[0].ActorTenant != "ten_ops" || !acc[0].CrossTenant {
		t.Fatalf("support access events: %+v", acc)
	}
	// audit failure fails closed
	e.setFailAudit(true)
	if d := e.g.Decide(ctx, op, ActRead, on(storeC, ResOrders, "o1")); d.Allowed() || d.Reason != ReasonAuditUnavailable {
		t.Fatalf("unaudited support access: %+v", d)
	}
	e.setFailAudit(false)
	// expiry
	e.advance(time.Hour)
	if d := e.g.Decide(ctx, op, ActRead, on(storeC, ResOrders, "o1")); d.Allowed() {
		t.Fatal("expired support grant still works")
	}
	// close before expiry
	g2, err := e.svc.OpenSupport(ctx, op, storeC, "ticket 43", 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.CloseSupport(ctx, op, storeC, g2.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if d := e.g.Decide(ctx, op, ActRead, on(storeC, ResOrders, "o1")); d.Allowed() {
		t.Fatal("closed support grant still works")
	}
	if len(e.eventsOf(EventSupportOpen)) != 3 || len(e.eventsOf(EventSupportClose)) != 1 {
		t.Fatalf("support open/close events: %d/%d", len(e.eventsOf(EventSupportOpen)), len(e.eventsOf(EventSupportClose)))
	}
}

func TestSupportOpenRequirements(t *testing.T) {
	e := newEnv(t)
	op := platformP("op-1", "ten_ops")
	cases := []struct {
		p      authz.Principal
		reason string
		ttl    time.Duration
		code   string
	}{
		{op, "", time.Hour, DenyReasonRequired},
		{op, "   ", time.Hour, DenyReasonRequired},
		{op, "bad\x00reason", time.Hour, DenyReasonRequired},
		{op, "ok", 0, DenyInvalidTTL},
		{op, "ok", 5 * time.Hour, DenyInvalidTTL},
		{authz.Principal{}, "ok", time.Hour, DenyUnauthenticated},
		{func() authz.Principal { a := agentP("bot", "ten_ops"); a.Platform = true; return a }(), "ok", time.Hour, DenyAgentActor},
	}
	for _, c := range cases {
		_, err := e.svc.OpenSupport(ctx, c.p, storeC, c.reason, c.ttl)
		wantCode(t, err, c.code)
	}
	if n := len(e.eventsOf(EventSupportOpen)); n != len(cases) {
		t.Fatalf("denied support attempts audited %d times, want %d", n, len(cases))
	}
	e.setFailAudit(true)
	if _, err := e.svc.OpenSupport(ctx, op, storeC, "ok", time.Hour); DenialCode(err) != DenyAuditUnavailable {
		t.Fatalf("unaudited support grant issued: %v", err)
	}
	if _, ok, _ := e.mem.ActiveSupport(ctx, "op-1", storeC.ID, t0); ok {
		t.Fatal("grant stored despite audit failure")
	}
}

// TestAgentDelegationLimits: agents act only through an agent membership
// under a live human delegator; the delegator's current role, the agent's
// own role, the caller's delegation scope and expiry all bound it.
func TestAgentDelegationLimits(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "owner", RoleOwner), member(storeA, "mia", RoleManager),
		agentMember(storeA, "bot", RoleCS, "mia", t0.Add(time.Hour)))
	bot := agentP("bot", "ten_1")

	if err := e.g.Check(ctx, bot, ActUpdate, on(storeA, ResOrders, "o1")); err != nil {
		t.Fatalf("agent within limits: %v", err)
	}
	// own role bounds it: cs cannot touch pages although mia can
	if e.g.Decide(ctx, bot, ActUpdate, on(storeA, ResPages, "p1")).Allowed() {
		t.Fatal("agent exceeded its own role")
	}
	// a human principal cannot use the agent membership, nor an agent a human one
	if e.g.Decide(ctx, userP("bot", "ten_1"), ActRead, on(storeA, ResOrders, "o1")).Allowed() {
		t.Fatal("human principal used an agent membership")
	}
	if d := e.g.Decide(ctx, agentP("mia", "ten_1"), ActRead, on(storeA, ResOrders, "o1")); d.Allowed() || d.Reason != authz.ReasonDelegationInvalid {
		t.Fatalf("agent principal used a human membership: %+v", d)
	}
	// caller-side delegation can only narrow: different delegator or narrower scope
	narrow := bot
	narrow.Delegation = &authz.Delegation{Delegator: "mia", ExpiresAt: t0.Add(time.Hour),
		Scope: []authz.Permission{{Resource: ResOrders, Action: ActRead}}}
	if !e.g.Decide(ctx, narrow, ActRead, on(storeA, ResOrders, "o1")).Allowed() {
		t.Fatal("narrowed agent lost in-scope access")
	}
	if d := e.g.Decide(ctx, narrow, ActUpdate, on(storeA, ResOrders, "o1")); d.Allowed() || d.Reason != authz.ReasonDelegationExceeded {
		t.Fatalf("narrowed scope ignored: %+v", d)
	}
	other := bot
	other.Delegation = &authz.Delegation{Delegator: "owner", ExpiresAt: t0.Add(time.Hour), Scope: RoleOwner.Permissions()}
	if e.g.Decide(ctx, other, ActRead, on(storeA, ResOrders, "o1")).Allowed() {
		t.Fatal("agent switched delegator")
	}
	// a platform flag on an agent never opens support
	plat := bot
	plat.Subject, plat.Platform = "ghost", true
	if e.g.Decide(ctx, plat, ActRead, on(storeA, ResOrders, "o1")).Allowed() {
		t.Fatal("platform agent reached a store")
	}
	// delegator demoted to finance_viewer: the agent loses order updates at once
	if _, err := e.svc.ChangeRole(ctx, userP("owner", "ten_1"), storeA, "mia", RoleFinanceViewer, ""); err != nil {
		t.Fatal(err)
	}
	if d := e.g.Decide(ctx, bot, ActUpdate, on(storeA, ResOrders, "o1")); d.Allowed() || d.Reason != authz.ReasonDelegationExceeded {
		t.Fatalf("agent above demoted delegator: %+v", d)
	}
	if !e.g.Decide(ctx, bot, ActRead, on(storeA, ResOrders, "o1")).Allowed() {
		t.Fatal("agent lost access both roles still allow")
	}
	// expiry
	e.advance(time.Hour)
	if d := e.g.Decide(ctx, bot, ActRead, on(storeA, ResOrders, "o1")); d.Allowed() || d.Reason != authz.ReasonDelegationInvalid {
		t.Fatalf("expired agent membership: %+v", d)
	}
}

func TestAgentRevokedWithDelegator(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "owner", RoleOwner), member(storeA, "mia", RoleManager),
		agentMember(storeA, "bot", RoleCS, "mia", t0.Add(time.Hour)))
	if err := e.svc.Remove(ctx, userP("owner", "ten_1"), storeA, "mia", "offboarded"); err != nil {
		t.Fatal(err)
	}
	if d := e.g.Decide(ctx, agentP("bot", "ten_1"), ActRead, on(storeA, ResOrders, "o1")); d.Allowed() || d.HTTPStatus() != 404 {
		t.Fatalf("agent outlived its delegator: %+v", d)
	}
	if _, err := e.mem.Get(ctx, storeA.ID, "bot"); err == nil {
		t.Fatal("agent membership not removed with its delegator")
	}
}

func TestOnDecisionSeesEveryDecision(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "alice", RoleCS))
	var got []Decision
	e.g.OnDecision = func(_ context.Context, d Decision) { got = append(got, d) }
	e.g.Decide(ctx, userP("alice", "ten_1"), ActRead, on(storeA, ResOrders, "o1"))
	e.g.Decide(ctx, userP("alice", "ten_1"), ActRead, on(storeB, ResOrders, "o1"))
	if len(got) != 2 || !got[0].Allowed() || got[1].Allowed() || got[0].Policy != "commerce.store@"+MatrixVersion {
		t.Fatalf("decisions: %+v", got)
	}
}
