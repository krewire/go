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
	if resMatch && actMatch {
		return true
	}

	// Support compound permissions e.g.
	// p is Permission{Resource: "tools", Action: "fs:read"} matching resource: "tools:fs", action: "read"
	// or p is Permission{Resource: "tools", Action: "*"} matching resource: "tools:fs", action: "read"
	reqStr := resource + ":" + action
	pStr := p.Resource + ":" + p.Action
	if pStr == "*:*" {
		return true
	}
	if p.Action == "*" && (strings.HasPrefix(resource, p.Resource+":") || strings.HasPrefix(reqStr, p.Resource+":")) {
		return true
	}
	if pStr == reqStr {
		return true
	}
	return false
}

// Role defines an authorization role grouping permissions with optional inheritance.
type Role struct {
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Permissions []Permission `json:"permissions"`
	Inherits    []string     `json:"inherits,omitempty"`
}

// Pre-defined agent and tool permissions
var (
	// Agent execution permissions
	PermAgentRun  = Permission{Resource: "agent", Action: "run"}
	PermAgentChat = Permission{Resource: "agent", Action: "chat"}

	// Tool-level execution permissions
	PermToolsFSRead  = Permission{Resource: "tools", Action: "fs:read"}
	PermToolsFSWrite = Permission{Resource: "tools", Action: "fs:write"}
	PermToolsExec    = Permission{Resource: "tools", Action: "exec"}
	PermToolsWeb     = Permission{Resource: "tools", Action: "web"}
)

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
			{Resource: "agent", Action: "*"},
			{Resource: "tools", Action: "*"},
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
			PermAgentRun,
			PermAgentChat,
			PermToolsFSRead,
			PermToolsFSWrite,
			PermToolsExec,
			PermToolsWeb,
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

// Pre-defined persona roles
var (
	RolePersonaCodingAssistant = Role{
		Name:        "CodingAssistant",
		Description: "Autonomous coding assistant with full workspace tool access",
		Permissions: []Permission{
			PermAgentRun,
			PermAgentChat,
			PermToolsFSRead,
			PermToolsFSWrite,
			PermToolsExec,
			PermToolsWeb,
		},
	}

	RolePersonaDevOpsRunner = Role{
		Name:        "DevOpsRunner",
		Description: "DevOps runner with execution, filesystem, and deployment permissions",
		Permissions: []Permission{
			PermAgentRun,
			PermToolsFSRead,
			PermToolsFSWrite,
			PermToolsExec,
			PermToolsWeb,
		},
	}

	RolePersonaViewerAssistant = Role{
		Name:        "ViewerAssistant",
		Description: "Read-only assistant restricted from file modifications and command execution",
		Permissions: []Permission{
			PermAgentChat,
			PermToolsFSRead,
			PermToolsWeb,
		},
	}
)
