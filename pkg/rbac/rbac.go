package rbac

import (
	"fmt"
	"strings"
)

// Permission defines an action that can be performed on a resource.
type Permission struct {
	Action   string `json:"action"`   // e.g. "read", "create", "delete", "*"
	Resource string `json:"resource"` // e.g. "apps", "billing", "audit", "*"
}

// String returns the canonical "resource:action" representation.
func (p Permission) String() string {
	return fmt.Sprintf("%s:%s", p.Resource, p.Action)
}

// ParsePermission parses a string like "apps:deploy" or "*" into a Permission.
func ParsePermission(s string) Permission {
	s = strings.TrimSpace(s)
	if s == "*" {
		return Permission{Resource: "*", Action: "*"}
	}

	parts := strings.SplitN(s, ":", 2)
	if len(parts) == 1 {
		return Permission{Resource: parts[0], Action: "*"}
	}
	return Permission{
		Resource: strings.TrimSpace(parts[0]),
		Action:   strings.TrimSpace(parts[1]),
	}
}

// Matches reports whether p satisfies the requested resource and action.
func (p Permission) Matches(action, resource string) bool {
	resMatch := p.Resource == "*" || p.Resource == resource
	actMatch := p.Action == "*" || p.Action == action
	return resMatch && actMatch
}

// Role defines an authorization role grouping permissions with optional inheritance.
type Role struct {
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Permissions []Permission `json:"permissions"`
	Inherits    []string     `json:"inherits,omitempty"`
}

// Pre-defined ecosystem system roles
var (
	RoleSuperAdmin = Role{
		Name:        "superadmin",
		Description: "Unrestricted platform administrator across all tenants",
		Permissions: []Permission{{Resource: "*", Action: "*"}},
	}

	RoleOrgAdmin = Role{
		Name:        "org_admin",
		Description: "Full administrative access within the tenant organization",
		Permissions: []Permission{
			{Resource: "apps", Action: "*"},
			{Resource: "members", Action: "*"},
			{Resource: "billing", Action: "*"},
			{Resource: "audit", Action: "read"},
		},
	}

	RoleDeveloper = Role{
		Name:        "developer",
		Description: "Can build, test, and deploy applications",
		Permissions: []Permission{
			{Resource: "apps", Action: "read"},
			{Resource: "apps", Action: "create"},
			{Resource: "apps", Action: "update"},
			{Resource: "apps", Action: "deploy"},
		},
	}

	RoleViewer = Role{
		Name:        "viewer",
		Description: "Read-only access across the organization",
		Permissions: []Permission{
			{Resource: "*", Action: "read"},
		},
	}
)
