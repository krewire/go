package authz

import (
	"reflect"
	"testing"
)

// FuzzEvaluate drives the evaluator with arbitrary principals and targets
// and asserts the contract invariants: no panic, deterministic output, and
// every allow satisfying authentication, tenant and scope requirements.
func FuzzEvaluate(f *testing.F) {
	f.Add("alice", "t1", "member", "read", "project", "t1", "alice", "", "", false, false)
	f.Add("root", "platform", "superadmin", "read", "project", "t2", "zed", "t2", "", true, false)
	f.Add("carol", "t1", "org_admin", "update", "project", "t1", "bob", "t1", "archived", false, false)
	f.Add("agent", "t1", "member", "read", "project", "t1", "alice", "", "", false, true)
	f.Add("", "", "", "", "", "", "", "", "", false, false)
	e := mustEvaluator(f)
	f.Fuzz(func(t *testing.T, sub, ptenant, role, action, rtype, rtenant, owner, scope, state string, platform, delegated bool) {
		p := catalogPrincipal(sub, ptenant, role)
		p.Platform = platform
		if delegated {
			p = agentFor(p, t0.Add(1), "project:read")
			p.Subject = sub
		}
		res := Resource{Type: rtype, ID: "id", TenantID: rtenant, OwnerID: owner, Attributes: map[string]string{"state": state}}
		req := Request{Principal: p, Action: action, Resource: res, ScopeTenant: scope, Time: t0}
		d := e.Evaluate(req)
		if again := e.Evaluate(req); !reflect.DeepEqual(d, again) {
			t.Fatalf("non-deterministic: %+v vs %+v", d, again)
		}
		if d.Contract != ContractVersion || (d.Effect == Allow) != d.Allowed() {
			t.Fatalf("malformed decision %+v", d)
		}
		if !d.Allowed() {
			if d.Rule != "" && d.Reason != ReasonExplicitDeny {
				t.Fatalf("denial names rule %q with reason %s", d.Rule, d.Reason)
			}
			return
		}
		switch {
		case sub == "" || ptenant == "" || rtenant == "":
			t.Fatalf("allowed without subject or tenants: %+v", d)
		case scope != "" && scope != rtenant:
			t.Fatalf("allowed with mismatched scope: %+v", d)
		case !e.actions[action] || !e.resources[rtype]:
			t.Fatalf("allowed unknown vocabulary: %+v", d)
		case state == "archived" && (action == "update" || action == "delete"):
			t.Fatalf("allow overrode an explicit deny: %+v", d)
		case delegated && action != "read":
			t.Fatalf("allowed outside delegated scope: %+v", d)
		case ptenant != rtenant && !(platform && !delegated && d.Rule == "platform-support-read"):
			t.Fatalf("cross-tenant allow off the platform path: %+v", d)
		}
	})
}
