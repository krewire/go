package authz

import (
	"fmt"
	"strings"
)

// Permission is a grant to perform Action on Resource. It mirrors the
// canonical Krewire Auth permission ("resource:action", "*" wildcards and
// compound resources such as "tools:fs") so grants issued by Auth and
// product catalogs evaluate identically here.
type Permission struct {
	Resource string `json:"resource"`
	Action   string `json:"action"`
}

// String returns the canonical "resource:action" form.
func (p Permission) String() string { return p.Resource + ":" + p.Action }

// ParsePermission parses "resource:action", "resource" (any action) or "*"
// (everything), matching Krewire Auth. Unlike a lenient parser it rejects
// empty segments and whitespace so a malformed grant can never widen access.
func ParsePermission(s string) (Permission, error) {
	if s == "*" {
		return Permission{Resource: "*", Action: "*"}, nil
	}
	res, act, found := strings.Cut(s, ":")
	if !found {
		act = "*"
	}
	if res == "" || act == "" || strings.ContainsAny(s, " \t\r\n") {
		return Permission{}, fmt.Errorf("authz: malformed permission %q", s)
	}
	return Permission{Resource: res, Action: act}, nil
}

// Matches reports whether p grants action on resource, using the Krewire Auth
// semantics: exact or "*" segments, "resource:*" covering compound
// resources ("tools:*" covers "tools:fs"), and compound actions ("tools" +
// "fs:read" equals "tools:fs" + "read"). Empty inputs never match.
func (p Permission) Matches(action, resource string) bool {
	if p.Resource == "" || p.Action == "" || action == "" || resource == "" {
		return false
	}
	if (p.Resource == "*" || p.Resource == resource) && (p.Action == "*" || p.Action == action) {
		return true
	}
	if p.Action == "*" && strings.HasPrefix(resource, p.Resource+":") {
		return true
	}
	return p.Resource+":"+p.Action == resource+":"+action
}

// grants reports whether any of perms grants action on resource.
func grants(perms []Permission, action, resource string) bool {
	for _, p := range perms {
		if p.Matches(action, resource) {
			return true
		}
	}
	return false
}
