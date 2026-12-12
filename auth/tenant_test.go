package auth

import (
	"context"
	"testing"
)

// TestIdentityFromClaimsTenant verifies only a string tenant_id claim binds the
// identity's typed TenantID; other shapes leave it empty so consumers fail closed.
func TestIdentityFromClaimsTenant(t *testing.T) {
	cases := []struct {
		name   string
		claims Claims
		want   string
	}{
		{"string claim", Claims{"sub": "u1", "tenant_id": "t1"}, "t1"},
		{"absent claim", Claims{"sub": "u1"}, ""},
		{"numeric claim", Claims{"sub": "u1", "tenant_id": float64(7)}, ""},
		{"array claim", Claims{"sub": "u1", "tenant_id": []any{"t1", "t2"}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, ok := identityFromClaims(c.claims, nil)
			if !ok {
				t.Fatal("identityFromClaims rejected a valid claim set")
			}
			if id.TenantID != c.want {
				t.Fatalf("TenantID = %q, want %q", id.TenantID, c.want)
			}
		})
	}
}

// TestWithUserBindsTypedTenant verifies a verified Auth user projects its
// tenant into the typed Identity field, keeping the legacy claim for
// compatibility.
func TestWithUserBindsTypedTenant(t *testing.T) {
	ctx := WithUser(context.Background(), &User{ID: "u1", TenantID: "t1", Roles: []string{"member"}})
	id := IdentityFrom(ctx)
	if id == nil || id.TenantID != "t1" || id.Subject != "u1" || id.Method != "session" {
		t.Fatalf("identity = %+v, want subject u1 tenant t1 via session", id)
	}
	if id.Claims["tenant_id"] != "t1" {
		t.Fatalf("legacy tenant_id claim = %v, want t1", id.Claims["tenant_id"])
	}
}
