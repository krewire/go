package authz

import (
	"errors"
	"reflect"
	"testing"
)

func TestEvaluateTable(t *testing.T) {
	e := mustEvaluator(t)
	alice := user("alice", "t1", "member")
	bob := user("bob", "t1", "member")
	carol := user("carol", "t1", "org_admin")
	dave := user("dave", "t2", "org_admin")
	root := catalogPrincipal("root", "platform", "superadmin")
	rootRoleOnly := user("root", "platform", "superadmin")
	rootDelegated := agentFor(root, t0.Add(1)) // delegation strips platform authority
	rootDelegated.Kind = KindUser
	rootDelegated.Delegation.Scope = []Permission{{Resource: "*", Action: "*"}}
	roleNoPerms := Principal{Subject: "erin", Kind: KindUser, TenantID: "t1", Roles: []string{"org_admin"}}
	permNoOwner := Principal{Subject: "eve", Kind: KindUser, TenantID: "t1", Permissions: []Permission{{"project", "read"}}}
	agent := agentFor(alice, t0.Add(1), "project:read")
	agentAll := agentFor(alice, t0.Add(1), "project:*")
	agentExpired := agentFor(alice, t0, "project:read")
	agentBare := alice
	agentBare.Kind = KindAgent

	pAlice := project("p-alice", "t1", "alice")
	pBob := project("p-bob", "t1", "bob")
	pAssigned := project("p-team", "t1", "bob", "alice")
	pOther := project("p-other", "t2", "zed")
	archived := project("p-arch", "t1", "alice")
	archived.Attributes = map[string]string{"state": "archived"}
	escalate := project("p-bob2", "t1", "bob")
	escalate.Attributes = map[string]string{"role": "org_admin", "owner": "alice", "tenant_id": "t1"}
	pubDoc := Resource{Type: "document", ID: "d1", TenantID: "t1", Attributes: map[string]string{"visibility": "public"}}
	pubDocT2 := pubDoc
	pubDocT2.TenantID = "t2"

	cases := []struct {
		name   string
		p      Principal
		action string
		res    Resource
		scope  string
		reason Reason
		rule   string
	}{
		// Positive paths.
		{"owner reads own", alice, "read", pAlice, "", ReasonAllowed, "member-own"},
		{"assignee reads assigned", alice, "read", pAssigned, "t1", ReasonAllowed, "member-own"},
		{"member creates in own tenant", alice, "create", Resource{Type: "project", TenantID: "t1"}, "", ReasonAllowed, "member-create"},
		{"admin manages tenant resource", carol, "update", pBob, "", ReasonAllowed, "admin-tenant"},
		{"public document readable in tenant", permNoOwner, "read", pubDoc, "", ReasonAllowed, "public-read"},
		{"platform principal explicit read path", root, "read", pOther, "", ReasonAllowed, "platform-support-read"},
		{"agent reads delegator's project", agent, "read", pAlice, "", ReasonAllowed, "member-own"},

		// IDOR / ownership.
		{"member substitutes another member's id", alice, "read", pBob, "", ReasonNoMatchingRule, ""},
		{"member updates another member's id", bob, "update", pAlice, "", ReasonNoMatchingRule, ""},
		{"permission without ownership", permNoOwner, "read", pBob, "", ReasonNoMatchingRule, ""},
		{"role without permission", roleNoPerms, "update", pBob, "", ReasonNoMatchingRule, ""},
		{"member lacks delete permission", alice, "delete", pAlice, "", ReasonNoMatchingRule, ""},
		{"resource attributes cannot escalate", alice, "update", escalate, "", ReasonNoMatchingRule, ""},
		{"agent cannot reach beyond delegator", agent, "read", pBob, "", ReasonNoMatchingRule, ""},

		// Tenant isolation.
		{"admin denied in other tenant", carol, "update", pOther, "", ReasonCrossTenant, ""},
		{"other-tenant admin denied", dave, "read", pAlice, "", ReasonCrossTenant, ""},
		{"public document in other tenant", alice, "read", pubDocT2, "", ReasonCrossTenant, ""},
		{"forged scope tenant", alice, "read", pAlice, "t2", ReasonScopeMismatch, ""},
		{"scope matching foreign resource", alice, "read", pOther, "t2", ReasonCrossTenant, ""},
		{"superadmin role string alone", rootRoleOnly, "read", pOther, "", ReasonCrossTenant, ""},
		{"platform write is not on the explicit path", root, "update", pOther, "", ReasonCrossTenant, ""},
		{"platform authority does not survive delegation", rootDelegated, "read", pOther, "", ReasonCrossTenant, ""},

		// Fail-closed structure.
		{"anonymous", Principal{}, "read", pAlice, "", ReasonUnauthenticated, ""},
		{"missing kind", Principal{Subject: "x", TenantID: "t1"}, "read", pAlice, "", ReasonInvalidPrincipal, ""},
		{"missing principal tenant", Principal{Subject: "x", Kind: KindUser}, "read", pAlice, "", ReasonMissingTenant, ""},
		{"unknown action", carol, "purge", pBob, "", ReasonUnknownAction, ""},
		{"empty action", carol, "", pBob, "", ReasonUnknownAction, ""},
		{"unknown resource type", carol, "read", Resource{Type: "secret", TenantID: "t1"}, "", ReasonUnknownResource, ""},
		{"wildcard resource type", carol, "read", Resource{Type: "*", TenantID: "t1"}, "", ReasonUnknownResource, ""},
		{"resource without tenant", carol, "read", Resource{Type: "project", ID: "p"}, "", ReasonIncompleteResource, ""},
		{"owner unknown", alice, "read", project("p-x", "t1", ""), "", ReasonNoMatchingRule, ""},

		// Deny precedence.
		{"explicit deny beats admin allow", carol, "update", archived, "", ReasonExplicitDeny, "deny-archived-mutation"},
		{"explicit deny beats owner allow", alice, "update", archived, "", ReasonExplicitDeny, "deny-archived-mutation"},
		{"agent delete denied explicitly", agentAll, "delete", pAlice, "", ReasonExplicitDeny, "deny-agent-delete"},

		// Delegation.
		{"agent outside delegated scope", agent, "update", pAlice, "", ReasonDelegationExceeded, ""},
		{"expired delegation", agentExpired, "read", pAlice, "", ReasonDelegationInvalid, ""},
		{"agent without delegation", agentBare, "read", pAlice, "", ReasonDelegationInvalid, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := e.Evaluate(Request{Principal: c.p, Action: c.action, Resource: c.res, ScopeTenant: c.scope, Time: t0})
			if d.Reason != c.reason || d.Rule != c.rule {
				t.Fatalf("decision = %s/%s rule %q, want %s rule %q (trace %+v)", d.Effect, d.Reason, d.Rule, c.reason, c.rule, d.Trace)
			}
			if d.Allowed() != (c.reason == ReasonAllowed) || (d.Effect == Allow) != d.Allowed() {
				t.Fatalf("effect %s inconsistent with reason %s", d.Effect, d.Reason)
			}
			if d.Contract != ContractVersion || d.Policy != "fixture@1" {
				t.Fatalf("decision not stamped: %+v", d)
			}
			if again := e.Evaluate(Request{Principal: c.p, Action: c.action, Resource: c.res, ScopeTenant: c.scope, Time: t0}); !reflect.DeepEqual(d, again) {
				t.Fatalf("non-deterministic decision:\n%+v\n%+v", d, again)
			}
		})
	}
}

func TestEvaluateExplainsEachRule(t *testing.T) {
	e := mustEvaluator(t)
	d := e.Evaluate(Request{Principal: user("alice", "t1", "member"), Action: "read", Resource: project("p", "t1", "bob"), Time: t0})
	want := []Step{
		{"deny-archived-mutation", Deny, false, "action"},
		{"deny-agent-delete", Deny, false, "action"},
		{"admin-tenant", Allow, false, "role"},
		{"member-own", Allow, false, "condition:owner_or_assigned"},
		{"member-create", Allow, false, "action"},
		{"public-read", Allow, false, "resource"},
		{"platform-support-read", Allow, false, "role"},
	}
	if !reflect.DeepEqual(d.Trace, want) {
		t.Fatalf("trace = %+v\nwant  %+v", d.Trace, want)
	}
	if d.Record().Trace != nil {
		t.Fatal("Record must drop the trace")
	}
}

func TestConditionFailuresFailClosed(t *testing.T) {
	boom := errors.New("store down")
	cases := []struct {
		name   string
		effect Effect
		eval   func(Request) (bool, error)
		want   Reason
	}{
		{"allow condition error", Allow, func(Request) (bool, error) { return true, boom }, ReasonNoMatchingRule},
		{"allow condition panic", Allow, func(Request) (bool, error) { panic("bug") }, ReasonNoMatchingRule},
		{"deny condition error", Deny, func(Request) (bool, error) { return false, boom }, ReasonExplicitDeny},
		{"deny condition panic", Deny, func(Request) (bool, error) { panic("bug") }, ReasonExplicitDeny},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rules := []Rule{{ID: "r", Effect: c.effect, Actions: []string{"*"}, Resources: []string{"*"},
				Conditions: []Condition{Fact("flaky", c.eval)}}}
			if c.effect == Deny {
				rules = append(rules, Rule{ID: "open", Effect: Allow, Actions: []string{"*"}, Resources: []string{"*"}})
			}
			e, err := New(Policy{Name: "p", Version: "1", Actions: []string{"read"}, Resources: []string{"x"}, Rules: rules})
			if err != nil {
				t.Fatal(err)
			}
			d := e.Evaluate(Request{Principal: user("u", "t"), Action: "read", Resource: Resource{Type: "x", TenantID: "t"}})
			if d.Reason != c.want {
				t.Fatalf("reason = %s, want %s", d.Reason, c.want)
			}
		})
	}
}

func TestNilEvaluatorDenies(t *testing.T) {
	var e *Evaluator
	d := e.Evaluate(Request{Principal: user("u", "t"), Action: "read", Resource: project("p", "t", "u")})
	if d.Allowed() || d.Reason != ReasonNoPolicy {
		t.Fatalf("nil evaluator decision = %+v", d)
	}
}

func TestNewRejectsInvalidPolicies(t *testing.T) {
	valid := func() Policy {
		return Policy{Name: "p", Version: "1", Actions: []string{"read"}, Resources: []string{"x"},
			Rules: []Rule{{ID: "r", Effect: Allow, Actions: []string{"read"}, Resources: []string{"x"}}}}
	}
	if _, err := New(valid()); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	cases := map[string]func(*Policy){
		"no name":                func(p *Policy) { p.Name = "" },
		"no version":             func(p *Policy) { p.Version = "" },
		"no actions":             func(p *Policy) { p.Actions = nil },
		"wildcard action":        func(p *Policy) { p.Actions = []string{"*"} },
		"duplicate resource":     func(p *Policy) { p.Resources = []string{"x", "x"} },
		"empty resource":         func(p *Policy) { p.Resources = []string{""} },
		"rule without id":        func(p *Policy) { p.Rules[0].ID = "" },
		"duplicate rule id":      func(p *Policy) { p.Rules = append(p.Rules, p.Rules[0]) },
		"bad effect":             func(p *Policy) { p.Rules[0].Effect = "maybe" },
		"cross-tenant deny":      func(p *Policy) { p.Rules[0].Effect, p.Rules[0].CrossTenant = Deny, true },
		"undeclared action":      func(p *Policy) { p.Rules[0].Actions = []string{"write"} },
		"empty rule resources":   func(p *Policy) { p.Rules[0].Resources = nil },
		"undeclared resource":    func(p *Policy) { p.Rules[0].Resources = []string{"y"} },
		"malformed permission":   func(p *Policy) { p.Rules[0].Permissions = []string{"x:"} },
		"whitespace permission":  func(p *Policy) { p.Rules[0].Permissions = []string{"x: read"} },
		"unknown kind":           func(p *Policy) { p.Rules[0].Kinds = []Kind{"robot"} },
		"condition without eval": func(p *Policy) { p.Rules[0].Conditions = []Condition{{Name: "c"}} },
		"condition without name": func(p *Policy) { p.Rules[0].Conditions = []Condition{Fact("", nil)} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := valid()
			mutate(&p)
			if _, err := New(p); !errors.Is(err, ErrInvalidPolicy) {
				t.Fatalf("err = %v, want ErrInvalidPolicy", err)
			}
		})
	}
}

func TestPolicyIsCopiedAtCompile(t *testing.T) {
	p := fixturePolicy()
	e, err := New(p)
	if err != nil {
		t.Fatal(err)
	}
	p.Rules[2].Roles[0] = "member" // would open admin-tenant to members
	d := e.Evaluate(Request{Principal: user("alice", "t1", "member"), Action: "update", Resource: project("p", "t1", "bob"), Time: t0})
	if d.Allowed() {
		t.Fatalf("mutating the source policy changed the compiled evaluator: %+v", d)
	}
}
