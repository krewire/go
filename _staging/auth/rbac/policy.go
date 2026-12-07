package rbac

import (
	"sync"
)

// Evaluator resolves and checks permissions for users and roles.
type Evaluator struct {
	mu    sync.RWMutex
	roles map[string]Role
}

// NewEvaluator creates a new permission Evaluator pre-populated with standard ecosystem roles.
func NewEvaluator() *Evaluator {
	e := &Evaluator{
		roles: make(map[string]Role),
	}

	e.RegisterRole(RoleSuperAdmin)
	e.RegisterRole(RoleOrgAdmin)
	e.RegisterRole(RoleDeveloper)
	e.RegisterRole(RoleViewer)
	e.RegisterRole(RolePersonaCodingAssistant)
	e.RegisterRole(RolePersonaDevOpsRunner)
	e.RegisterRole(RolePersonaViewerAssistant)

	return e
}

// RegisterRole registers or replaces a role in the policy evaluator.
func (e *Evaluator) RegisterRole(role Role) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.roles[role.Name] = role
}

// ResolvePermissions computes all effective permissions for a set of roles including inheritance.
func (e *Evaluator) ResolvePermissions(roleNames []string) []Permission {
	e.mu.RLock()
	defer e.mu.RUnlock()

	visited := make(map[string]bool)
	var permissions []Permission

	var walk func(name string)
	walk = func(name string) {
		if visited[name] {
			return
		}
		visited[name] = true

		role, ok := e.roles[name]
		if !ok {
			return
		}

		permissions = append(permissions, role.Permissions...)
		for _, parent := range role.Inherits {
			walk(parent)
		}
	}

	for _, name := range roleNames {
		walk(name)
	}

	return permissions
}

// HasPermission checks if the given user roles grant permission for action on resource.
func (e *Evaluator) HasPermission(roles []string, action, resource string) bool {
	permissions := e.ResolvePermissions(roles)
	for _, p := range permissions {
		if p.Matches(action, resource) {
			return true
		}
	}
	return false
}

// Can checks whether a user has permission to perform an action on a resource within a target tenant.
func (e *Evaluator) Can(userTenantID string, userRoles []string, targetTenantID, action, resource string) bool {
	// 1. SuperAdmin bypasses tenant boundaries
	for _, r := range userRoles {
		if r == RoleSuperAdmin.Name {
			return true
		}
	}

	// 2. Strict Multi-Tenant Isolation
	if targetTenantID != "" && userTenantID != targetTenantID {
		return false
	}

	// 3. Permission Evaluation
	return e.HasPermission(userRoles, action, resource)
}
