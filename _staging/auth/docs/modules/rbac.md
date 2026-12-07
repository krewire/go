# Module `rbac`

**Import path:** `github.com/krewire/services/auth/rbac`

## Purpose & Security Role

The `rbac` module provides tenant-aware Role-Based Access Control (RBAC) primitives: structured `resource:action` permissions, compound permission matching, role definitions with inheritance, and a thread-safe `Evaluator`.

Security invariants enforced by `rbac`:

- **Strict Multi-Tenant Isolation**: `Evaluator.Can(userTenantID, userRoles, targetTenantID, action, resource)` denies access whenever `targetTenantID != ""` and `userTenantID != targetTenantID`, unless the caller holds `RoleSuperAdmin` (`"superadmin"`).
- **Cycle-Safe Role Inheritance**: `Evaluator.ResolvePermissions` tracks visited roles in a map while walking `Role.Inherits`, preventing infinite recursion on cyclic role graphs.
- **Compound & Wildcard Matching**: `Permission.Matches` supports exact matches (`apps:deploy`), resource/action wildcards (`*:*`, `apps:*`, `*:read`), and compound hierarchical permissions (e.g., `Permission{Resource: "tools", Action: "*"}` satisfies `resource: "tools:fs", action: "read"`).

Note: `rbac` supplies the evaluation engine and baseline ecosystem roles; individual Krewire products own their domain-specific authorization policies.

## Architectural Position

- **Layer**: Layer 4 (IAM) zero-dependency leaf domain module.
- **Dependencies**: Pure Go standard library (`fmt`, `strings`, `sync`). Zero internal or third-party dependencies.
- **Layering & Lateral Decoupling**: Enforced by `conformance/layering_test.go`, `rbac` must never import `middleware`, `cmd`, or `internal`.

## Core Concepts & APIs

### Permissions & Roles

- `Permission`: `{Action, Resource}` with `String()` (`"resource:action"`), `ParsePermission(s string)`, and `Matches(action, resource string) bool`.
- `Role`: `{Name, Description, Permissions []Permission, Inherits []string}`.
- Pre-defined agent/tool permissions: `PermAgentRun`, `PermAgentChat`, `PermToolsFSRead`, `PermToolsFSWrite`, `PermToolsExec`, `PermToolsWeb`.
- Pre-defined system roles: `RoleSuperAdmin`, `RoleOrgAdmin`, `RoleDeveloper`, `RoleViewer`.
- Pre-defined persona roles: `RolePersonaCodingAssistant`, `RolePersonaDevOpsRunner`, `RolePersonaViewerAssistant`.

### Policy Evaluator

- `Evaluator` & `NewEvaluator() *Evaluator`: Thread-safe (`sync.RWMutex`) role registry pre-populated with the 7 standard system and persona roles.
- `(*Evaluator).RegisterRole(role Role)`: Registers or replaces a role definition.
- `(*Evaluator).ResolvePermissions(roleNames []string) []Permission`: Computes all effective permissions across inherited roles.
- `(*Evaluator).HasPermission(roles []string, action, resource string) bool`: Evaluates permissions without tenant checks.
- `(*Evaluator).Can(userTenantID string, userRoles []string, targetTenantID, action, resource string) bool`: Enforces `superadmin` bypass, tenant isolation, and permission matching.

## Realistic Usage Examples

### Custom Role Registration and Tenant-Scoped Evaluation

```go
package main

import (
	"fmt"

	"github.com/krewire/services/auth/rbac"
)

func checkAccess() {
	eval := rbac.NewEvaluator()
	eval.RegisterRole(rbac.Role{
		Name:     "release_manager",
		Inherits: []string{"developer"},
		Permissions: []rbac.Permission{
			rbac.ParsePermission("releases:approve"),
		},
	})

	// Allowed within the user's own tenant:
	ok := eval.Can("ten_acme", []string{"release_manager"}, "ten_acme", "approve", "releases")
	// Denied across tenant boundaries:
	crossTenant := eval.Can("ten_acme", []string{"release_manager"}, "ten_other", "approve", "releases")

	fmt.Println("same tenant:", ok, "cross tenant:", crossTenant)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./rbac
go vet ./rbac/...
go test -v ./rbac/...
CGO_ENABLED=0 go build ./rbac/...
```
