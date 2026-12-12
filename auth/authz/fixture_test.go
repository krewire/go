package authz

import (
	"testing"
	"time"
)

// The fixture is a generic product policy used across the tests. It is not a
// real product's catalog: it only exercises every primitive.
var (
	t0      = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	catalog = Mapper{
		RolePermissions: map[string][]string{
			"member":     {"project:read", "project:update", "project:create", "document:read", "document:update"},
			"org_admin":  {"project:*", "document:*", "audit:read"},
			"superadmin": {"*"},
		},
		PlatformRoles: []string{"superadmin"},
	}
)

func fixturePolicy() Policy {
	return Policy{
		Name: "fixture", Version: "1",
		Actions:   []string{"read", "create", "update", "delete"},
		Resources: []string{"project", "document", "audit"},
		Rules: []Rule{
			{ID: "deny-archived-mutation", Effect: Deny, Actions: []string{"update", "delete"}, Resources: []string{"*"},
				Conditions: []Condition{Attr("state", "archived")}},
			{ID: "deny-agent-delete", Effect: Deny, Actions: []string{"delete"}, Resources: []string{"*"}, Kinds: []Kind{KindAgent}},
			{ID: "admin-tenant", Effect: Allow, Actions: []string{"*"}, Resources: []string{"project", "document"},
				Roles: []string{"org_admin"}, Permissions: []string{RequestPermission}},
			{ID: "member-own", Effect: Allow, Actions: []string{"read", "update"}, Resources: []string{"project", "document"},
				Permissions: []string{RequestPermission}, Conditions: []Condition{OwnerOrAssigned()}},
			{ID: "member-create", Effect: Allow, Actions: []string{"create"}, Resources: []string{"project"},
				Permissions: []string{RequestPermission}},
			{ID: "public-read", Effect: Allow, Actions: []string{"read"}, Resources: []string{"document"},
				Conditions: []Condition{Attr("visibility", "public")}},
			{ID: "platform-support-read", Effect: Allow, Actions: []string{"read"}, Resources: []string{"*"},
				Roles: []string{"superadmin"}, Permissions: []string{RequestPermission}, CrossTenant: true},
		},
	}
}

func mustEvaluator(t testing.TB) *Evaluator {
	t.Helper()
	e, err := New(fixturePolicy())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func user(sub, tenant string, roles ...string) Principal {
	p := catalogPrincipal(sub, tenant, roles...)
	p.Platform = false
	return p
}

// catalogPrincipal maps through the fixture catalog, platform roles included.
func catalogPrincipal(sub, tenant string, roles ...string) Principal {
	p := Principal{Subject: sub, Kind: KindUser, TenantID: tenant, Roles: roles}
	for _, r := range roles {
		for _, s := range catalog.RolePermissions[r] {
			pm, _ := ParsePermission(s)
			p.Permissions = append(p.Permissions, pm)
		}
	}
	for _, r := range roles {
		for _, pr := range catalog.PlatformRoles {
			p.Platform = p.Platform || r == pr
		}
	}
	return p
}

func agentFor(delegator Principal, exp time.Time, scope ...string) Principal {
	a := delegator
	a.Subject, a.Kind, a.Platform = "agent-1", KindAgent, false
	d := &Delegation{Delegator: delegator.Subject, ExpiresAt: exp}
	for _, s := range scope {
		pm, _ := ParsePermission(s)
		d.Scope = append(d.Scope, pm)
	}
	a.Delegation = d
	return a
}

func project(id, tenant, owner string, assignees ...string) Resource {
	return Resource{Type: "project", ID: id, TenantID: tenant, OwnerID: owner, Assignees: assignees}
}
