package storeaccess

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInvitationFlow(t *testing.T) {
	e := newEnv(t)
	owner := userP("olga", "ten_1")
	if _, err := e.svc.Found(ctx, owner, storeA); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Found(ctx, userP("x", "ten_1"), storeA)
	wantCode(t, err, DenyStoreExists)

	m, err := e.svc.Invite(ctx, owner, storeA, "ivan", "ten_1", RoleCS)
	if err != nil || m.Status != StatusInvited || m.InvitedBy != "olga" {
		t.Fatalf("invite = %+v, %v", m, err)
	}
	_, err = e.svc.Invite(ctx, owner, storeA, "ivan", "ten_1", RoleCS)
	wantCode(t, err, DenyAlreadyMember)
	_, err = e.svc.Invite(ctx, owner, storeA, "zed", "ten_2", RoleCS)
	wantCode(t, err, DenyCrossTenant)
	_, err = e.svc.Accept(ctx, userP("someone", "ten_1"), storeA)
	wantCode(t, err, DenyNotInvited)
	if m, err := e.svc.Accept(ctx, userP("ivan", "ten_1"), storeA); err != nil || m.Status != StatusActive {
		t.Fatalf("accept = %+v, %v", m, err)
	}
	if err := e.g.Check(ctx, userP("ivan", "ten_1"), ActUpdate, on(storeA, ResOrders, "o1")); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.Invite(ctx, owner, storeA, "late", "ten_1", RoleCS); err != nil {
		t.Fatal(err)
	}
	e.advance(8 * 24 * time.Hour)
	_, err = e.svc.Accept(ctx, userP("late", "ten_1"), storeA)
	wantCode(t, err, DenyInviteExpired)
	if _, err := e.svc.Invite(ctx, owner, storeA, "late", "ten_1", RoleCS); err != nil {
		t.Fatalf("re-invite after expiry: %v", err)
	}
}

// TestNoEscalation: staff never grant, assign or remove beyond their own
// role; only owners touch owners; nobody changes their own membership.
func TestNoEscalation(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "olga", RoleOwner), member(storeA, "mia", RoleManager), member(storeA, "max", RoleManager),
		member(storeA, "cora", RoleCS), member(storeA, "fin", RoleFinanceViewer), member(storeB, "bea", RoleOwner))
	mia, cora := userP("mia", "ten_1"), userP("cora", "ten_1")

	_, err := e.svc.Invite(ctx, mia, storeA, "new", "ten_1", RoleOwner)
	wantCode(t, err, DenyExceedsAuthority)
	_, err = e.svc.Invite(ctx, cora, storeA, "new", "ten_1", RoleCS)
	wantCode(t, err, DenyForbidden)
	_, err = e.svc.ChangeRole(ctx, mia, storeA, "cora", RoleOwner, "")
	wantCode(t, err, DenyExceedsAuthority)
	_, err = e.svc.ChangeRole(ctx, mia, storeA, "olga", RoleCS, "")
	wantCode(t, err, DenyExceedsAuthority)
	_, err = e.svc.ChangeRole(ctx, mia, storeA, "mia", RoleOwner, "")
	wantCode(t, err, DenySelfChange)
	_, err = e.svc.ChangeRole(ctx, cora, storeA, "fin", RoleCS, "")
	wantCode(t, err, DenyForbidden)
	// owner-cannot-be-removed-by-staff
	wantCode(t, e.svc.Remove(ctx, mia, storeA, "olga", "coup"), DenyExceedsAuthority)
	wantCode(t, e.svc.Remove(ctx, cora, storeA, "olga", "coup"), DenyForbidden)
	// cross-store: owner of B cannot manage A
	wantCode(t, e.svc.Remove(ctx, userP("bea", "ten_1"), storeA, "cora", ""), DenyNotMember)
	_, err = e.svc.Invite(ctx, userP("bea", "ten_1"), storeA, "new", "ten_1", RoleCS)
	wantCode(t, err, DenyNotMember)
	// cross-tenant principal
	_, err = e.svc.Invite(ctx, userP("olga", "ten_2"), storeA, "new", "ten_1", RoleCS)
	wantCode(t, err, DenyNotMember)
	// agents never manage staff
	_, err = e.svc.Invite(ctx, agentP("bot", "ten_1"), storeA, "new", "ten_1", RoleCS)
	wantCode(t, err, DenyAgentActor)

	// allowed paths still work
	if _, err := e.svc.ChangeRole(ctx, mia, storeA, "cora", RoleContentEditor, "moved team"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Remove(ctx, mia, storeA, "max", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ChangeRole(ctx, userP("olga", "ten_1"), storeA, "mia", RoleOwner, "co-owner"); err != nil {
		t.Fatal(err)
	}
	if denied := e.eventsOf(EventRoleChange); len(denied) != 6 {
		t.Fatalf("role change events = %d, want 6 (4 denied + 2 success)", len(denied))
	}
}

func TestLastOwnerCannotBeRemovedOrDemoted(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "olga", RoleOwner), member(storeA, "otto", RoleOwner), member(storeA, "mia", RoleManager))
	olga, otto := userP("olga", "ten_1"), userP("otto", "ten_1")

	if _, err := e.svc.ChangeRole(ctx, olga, storeA, "otto", RoleManager, "step down"); err != nil {
		t.Fatal(err)
	}
	// otto (now manager) cannot remove or demote the last owner
	wantCode(t, e.svc.Remove(ctx, otto, storeA, "olga", ""), DenyExceedsAuthority)
	_, err := e.svc.ChangeRole(ctx, otto, storeA, "olga", RoleManager, "")
	wantCode(t, err, DenyExceedsAuthority)
	// the last owner cannot leave or demote itself
	wantCode(t, e.svc.Leave(ctx, olga, storeA), DenyLastOwner)
	_, err = e.svc.ChangeRole(ctx, olga, storeA, "olga", RoleManager, "")
	wantCode(t, err, DenySelfChange)
	// an invited owner does not count
	if _, err := e.svc.Invite(ctx, olga, storeA, "ola", "ten_1", RoleOwner); err != nil {
		t.Fatal(err)
	}
	wantCode(t, e.svc.Leave(ctx, olga, storeA), DenyLastOwner)
	if err := e.svc.Leave(ctx, userP("mia", "ten_1"), storeA); err != nil {
		t.Fatalf("non-owner leave: %v", err)
	}
	if m, err := e.mem.Get(ctx, storeA.ID, "olga"); err != nil || m.Role != RoleOwner || m.Status != StatusActive {
		t.Fatalf("owner changed: %+v %v", m, err)
	}
}

// TestConcurrentOwnerRemoval: two owners removing each other concurrently
// never leave the store ownerless.
func TestConcurrentOwnerRemoval(t *testing.T) {
	for i := 0; i < 50; i++ {
		e := newEnv(t)
		e.seed(member(storeA, "a", RoleOwner), member(storeA, "b", RoleOwner))
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for j, pair := range [][2]string{{"a", "b"}, {"b", "a"}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[j] = e.svc.Remove(ctx, userP(pair[0], "ten_1"), storeA, pair[1], "race")
			}()
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("exactly one removal must win: %v / %v", errs[0], errs[1])
		}
		var owners int
		for _, u := range []string{"a", "b"} {
			if m, err := e.mem.Get(ctx, storeA.ID, u); err == nil && m.Role == RoleOwner {
				owners++
			}
		}
		if owners != 1 {
			t.Fatalf("owners left = %d", owners)
		}
	}
}

// TestRoleChangesAreAudited: every change carries actor, target, before and
// after roles and reason; denials are audited; an audit failure changes
// nothing.
func TestRoleChangesAreAudited(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "olga", RoleOwner), member(storeA, "cora", RoleCS))
	olga := userP("olga", "ten_1")
	if _, err := e.svc.ChangeRole(ctx, olga, storeA, "cora", RoleManager, "promotion"); err != nil {
		t.Fatal(err)
	}
	ev := e.eventsOf(EventRoleChange)
	if len(ev) != 1 {
		t.Fatalf("events = %+v", ev)
	}
	got := ev[0]
	if got.Contract != ContractVersion || got.Outcome != OutcomeSuccess || got.ActorID != "olga" || got.TargetID != "cora" ||
		got.RoleBefore != RoleCS || got.RoleAfter != RoleManager || got.Reason != "promotion" || got.StoreID != "st_a" ||
		got.TenantID != "ten_1" || !got.Time.Equal(t0) {
		t.Fatalf("event = %+v", got)
	}
	_, err := e.svc.ChangeRole(ctx, userP("cora", "ten_1"), storeA, "olga", RoleCS, "")
	wantCode(t, err, DenyExceedsAuthority)
	if d := e.eventsOf(EventRoleChange)[1]; d.Outcome != OutcomeDenied || d.Denial != DenyExceedsAuthority || d.RoleBefore != RoleOwner {
		t.Fatalf("denied event = %+v", d)
	}

	e.setFailAudit(true)
	_, err = e.svc.ChangeRole(ctx, olga, storeA, "cora", RoleCS, "")
	wantCode(t, err, DenyAuditUnavailable)
	wantCode(t, e.svc.Remove(ctx, olga, storeA, "cora", ""), DenyAuditUnavailable)
	if m, _ := e.mem.Get(ctx, storeA.ID, "cora"); m.Role != RoleManager {
		t.Fatalf("unaudited change persisted: %+v", m)
	}
}

func TestDelegateLimits(t *testing.T) {
	e := newEnv(t)
	e.seed(member(storeA, "olga", RoleOwner), member(storeA, "cora", RoleCS), member(storeB, "bea", RoleOwner))
	cora := userP("cora", "ten_1")
	_, err := e.svc.Delegate(ctx, cora, storeA, "bot", RoleManager, time.Hour, "")
	wantCode(t, err, DenyExceedsAuthority)
	_, err = e.svc.Delegate(ctx, userP("olga", "ten_1"), storeA, "bot", RoleOwner, time.Hour, "")
	wantCode(t, err, DenyExceedsAuthority)
	_, err = e.svc.Delegate(ctx, cora, storeA, "bot", RoleCS, 0, "")
	wantCode(t, err, DenyInvalidTTL)
	_, err = e.svc.Delegate(ctx, cora, storeA, "bot", RoleCS, 31*24*time.Hour, "")
	wantCode(t, err, DenyInvalidTTL)
	_, err = e.svc.Delegate(ctx, userP("bea", "ten_1"), storeA, "bot", RoleCS, time.Hour, "")
	wantCode(t, err, DenyNotMember)
	_, err = e.svc.Delegate(ctx, agentP("bot0", "ten_1"), storeA, "bot", RoleCS, time.Hour, "")
	wantCode(t, err, DenyAgentActor)
	_, err = e.svc.Delegate(ctx, cora, storeA, "olga", RoleCS, time.Hour, "")
	wantCode(t, err, DenyAlreadyMember)

	m, err := e.svc.Delegate(ctx, cora, storeA, "bot", RoleCS, time.Hour, "inbox triage")
	if err != nil || m.Kind != MemberAgent || m.DelegatedBy != "cora" || !m.ExpiresAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("delegate = %+v, %v", m, err)
	}
	if err := e.g.Check(ctx, agentP("bot", "ten_1"), ActUpdate, on(storeA, ResOrders, "o1")); err != nil {
		t.Fatal(err)
	}
	// an owner cannot widen another member's agent beyond its delegator
	_, err = e.svc.ChangeRole(ctx, userP("olga", "ten_1"), storeA, "bot", RoleManager, "")
	wantCode(t, err, DenyExceedsAuthority)
	// the delegator may revoke its own agent without staff permissions
	if err := e.svc.Remove(ctx, cora, storeA, "bot", "done"); err != nil {
		t.Fatal(err)
	}
	if e.g.Decide(ctx, agentP("bot", "ten_1"), ActRead, on(storeA, ResOrders, "o1")).Allowed() {
		t.Fatal("revoked agent still allowed")
	}
	if n := len(e.eventsOf(EventDelegate)); n != 8 {
		t.Fatalf("delegate events = %d, want 8", n)
	}
}

// TestImportBoundary keeps the package on the standard library plus core
// auth/authz (the commerce root package stays errs/model only).
func TestImportBoundary(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			for _, imp := range f.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				first, _, _ := strings.Cut(path, "/")
				if strings.Contains(first, ".") && path != "pkg.krewire.com/go/security/auth/authz" {
					t.Errorf("%s imports %q", name, path)
				}
			}
		}
	}
}
