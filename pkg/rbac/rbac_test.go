package rbac_test

import (
	"testing"

	"github.com/krewire/auth/pkg/rbac"
)

func TestPermission_Matching(t *testing.T) {
	perm := rbac.ParsePermission("apps:deploy")
	if !perm.Matches("deploy", "apps") {
		t.Error("expected apps:deploy to match (deploy, apps)")
	}
	if perm.Matches("delete", "apps") {
		t.Error("apps:deploy must not match (delete, apps)")
	}

	// Wildcard action
	wildAct := rbac.ParsePermission("billing:*")
	if !wildAct.Matches("read", "billing") || !wildAct.Matches("charge", "billing") {
		t.Error("billing:* must match any action on billing")
	}

	// Global wildcard
	super := rbac.ParsePermission("*")
	if !super.Matches("anything", "anywhere") {
		t.Error("* must match all resources and actions")
	}
}

func TestEvaluator_RoleInheritance(t *testing.T) {
	eval := rbac.NewEvaluator()

	// Register custom roles: "lead" inherits from "developer", "developer" inherits from "viewer"
	eval.RegisterRole(rbac.Role{
		Name:     "lead",
		Inherits: []string{"developer"},
		Permissions: []rbac.Permission{
			{Resource: "apps", Action: "promote"},
		},
	})

	// Lead should have its own permission (promote), developer's (deploy), and viewer's (read)
	if !eval.HasPermission([]string{"lead"}, "promote", "apps") {
		t.Error("lead must have apps:promote")
	}
	if !eval.HasPermission([]string{"lead"}, "deploy", "apps") {
		t.Error("lead must inherit apps:deploy from developer")
	}

	// Viewer cannot deploy
	if eval.HasPermission([]string{"viewer"}, "deploy", "apps") {
		t.Error("viewer must not have apps:deploy")
	}
	if !eval.HasPermission([]string{"viewer"}, "read", "apps") {
		t.Error("viewer must have apps:read")
	}
}

func TestEvaluator_MultiTenantIsolation(t *testing.T) {
	eval := rbac.NewEvaluator()

	userTenant := "tenant_alpha"
	targetTenant := "tenant_beta"

	// 1. OrgAdmin in tenant_alpha CANNOT access tenant_beta
	allowed := eval.Can(userTenant, []string{"org_admin"}, targetTenant, "deploy", "apps")
	if allowed {
		t.Fatal("tenant boundary violation: org_admin accessed different tenant")
	}

	// 2. OrgAdmin in tenant_alpha CAN access tenant_alpha
	allowedSame := eval.Can(userTenant, []string{"org_admin"}, userTenant, "deploy", "apps")
	if !allowedSame {
		t.Fatal("org_admin must have access to its own tenant")
	}

	// 3. SuperAdmin can access any tenant
	allowedSuper := eval.Can(userTenant, []string{"superadmin"}, targetTenant, "deploy", "apps")
	if !allowedSuper {
		t.Fatal("superadmin must be able to access any tenant")
	}
}
