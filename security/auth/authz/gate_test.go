package authz_test

import (
	"context"
	"errors"
	"testing"

	"pkg.krewire.com/go/security/auth/authz"
)

type docResource struct {
	OwnerID string
}

type docPolicy struct{}

func (docPolicy) Can(_ context.Context, subject any, action string, res docResource) (bool, error) {
	uid, _ := subject.(string)
	if action == "update" || action == "delete" {
		return uid != "" && uid == res.OwnerID, nil
	}
	return action == "view", nil
}

func TestPolicyGate(t *testing.T) {
	gate := authz.NewGate()
	var g authz.Gate = gate
	authz.RegisterResourcePolicy[docResource](gate, docPolicy{})

	ctx := context.Background()
	res := docResource{OwnerID: "u-1"}

	if err := g.Authorize(ctx, "u-1", "update", res); err != nil {
		t.Fatalf("owner should be authorized: %v", err)
	}
	if err := g.Authorize(ctx, "u-2", "update", &res); !errors.Is(err, authz.ErrForbidden) {
		t.Fatalf("non-owner error = %v, want ErrForbidden", err)
	}

	gate.Define("admin.access", func(_ context.Context, subject any, _ any) (bool, error) {
		return subject == "admin", nil
	})
	ok, err := g.Allows(ctx, "admin", "admin.access", nil)
	if err != nil || !ok {
		t.Fatalf("expected admin ability to pass, got (%v, %v)", ok, err)
	}
}
