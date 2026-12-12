package authz

import "testing"

func TestParsePermission(t *testing.T) {
	ok := map[string]Permission{
		"*":             {"*", "*"},
		"apps":          {"apps", "*"},
		"apps:deploy":   {"apps", "deploy"},
		"tools:fs:read": {"tools", "fs:read"},
	}
	for in, want := range ok {
		if got, err := ParsePermission(in); err != nil || got != want {
			t.Errorf("ParsePermission(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", ":", "apps:", ":read", " apps:read", "apps :read", "apps:re ad"} {
		if _, err := ParsePermission(in); err == nil {
			t.Errorf("ParsePermission(%q) accepted a malformed permission", in)
		}
	}
}

// TestPermissionMatchesAuthSemantics pins the Krewire Auth rbac matching
// rules so grants evaluate identically in Auth and in core.
func TestPermissionMatchesAuthSemantics(t *testing.T) {
	cases := []struct {
		perm             string
		action, resource string
		want             bool
	}{
		{"*", "delete", "apps", true},
		{"apps:*", "deploy", "apps", true},
		{"apps:read", "read", "apps", true},
		{"apps:read", "update", "apps", false},
		{"apps:read", "read", "billing", false},
		{"*:read", "read", "audit", true},
		{"*:read", "update", "audit", false},
		{"tools", "read", "tools:fs", true},
		{"tools:fs:read", "read", "tools:fs", true},
		{"tools:fs:read", "write", "tools:fs", false},
		{"tools:*", "exec", "tools:shell", true},
		{"tool:*", "exec", "tools:shell", false},
		{"apps:read", "", "apps", false},
		{"apps:read", "read", "", false},
	}
	for _, c := range cases {
		p, err := ParsePermission(c.perm)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Matches(c.action, c.resource); got != c.want {
			t.Errorf("%s matches (%s, %s) = %v, want %v", c.perm, c.action, c.resource, got, c.want)
		}
	}
	if (Permission{}).Matches("read", "apps") {
		t.Error("zero permission must never match")
	}
}
