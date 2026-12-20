package rbac_test

import (
	"testing"

	"pkg.krewire.com/go/security/auth/rbac"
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

	// Tool and agent permissions
	if !rbac.PermAgentRun.Matches("run", "agent") {
		t.Error("PermAgentRun must match (run, agent)")
	}
	if !rbac.PermToolsFSRead.Matches("fs:read", "tools") {
		t.Error("PermToolsFSRead must match (fs:read, tools)")
	}
	if !rbac.PermToolsFSRead.Matches("read", "tools:fs") {
		t.Error("PermToolsFSRead must match (read, tools:fs)")
	}
	if !rbac.PermToolsExec.Matches("exec", "tools") {
		t.Error("PermToolsExec must match (exec, tools)")
	}
}

func TestEvaluator_AgentAndToolPermissions(t *testing.T) {
	eval := rbac.NewEvaluator()

	// Developer can run agent, write files, exec commands
	if !eval.HasPermission([]string{"developer"}, "run", "agent") {
		t.Error("developer must have agent:run")
	}
	if !eval.HasPermission([]string{"developer"}, "fs:write", "tools") {
		t.Error("developer must have tools:fs:write")
	}
	if !eval.HasPermission([]string{"developer"}, "exec", "tools") {
		t.Error("developer must have tools:exec")
	}

	// Viewer cannot execute commands or write files
	if eval.HasPermission([]string{"viewer"}, "exec", "tools") {
		t.Error("viewer must not have tools:exec")
	}
	if eval.HasPermission([]string{"viewer"}, "fs:write", "tools") {
		t.Error("viewer must not have tools:fs:write")
	}

	// Persona roles
	if !eval.HasPermission([]string{"CodingAssistant"}, "exec", "tools") {
		t.Error("CodingAssistant persona must have tools:exec")
	}
	if eval.HasPermission([]string{"ViewerAssistant"}, "exec", "tools") {
		t.Error("ViewerAssistant persona must not have tools:exec")
	}
	if !eval.HasPermission([]string{"ViewerAssistant"}, "fs:read", "tools") {
		t.Error("ViewerAssistant persona must have tools:fs:read")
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
