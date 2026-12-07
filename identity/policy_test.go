package identity_test

import (
	"context"
	"errors"
	"testing"

	"github.com/krewire/services/auth/identity"
)

func TestImmutableSuperadminPolicy(t *testing.T) {
	ctx := context.Background()
	mem := identity.NewMemoryUserStore()
	store := identity.NewPolicyEnforcedUserStore(mem, identity.NewImmutableSuperadminPolicy("admin@krewire.com"))

	super := &identity.User{
		TenantID: "default",
		Email:    "admin@krewire.com",
		Name:     "Krewire Superadmin",
		Roles:    []string{"superadmin", "org_admin"},
		Status:   "active",
	}
	if err := store.CreateUser(ctx, super); err != nil {
		t.Fatalf("CreateUser superadmin: %v", err)
	}

	regular := &identity.User{
		TenantID: "default",
		Email:    "dev@krewire.com",
		Name:     "Developer",
		Roles:    []string{"developer"},
		Status:   "active",
	}
	if err := store.CreateUser(ctx, regular); err != nil {
		t.Fatalf("CreateUser regular: %v", err)
	}

	// 1. Delete, password change, MFA change, backup codes on superadmin must be blocked.
	if err := store.DeleteUser(ctx, super.ID); !errors.Is(err, identity.ErrImmutablePrincipal) {
		t.Fatalf("DeleteUser superadmin err=%v, want ErrImmutablePrincipal", err)
	}
	if err := store.UpdatePassword(ctx, super.ID, "new-hash"); !errors.Is(err, identity.ErrImmutablePrincipal) {
		t.Fatalf("UpdatePassword superadmin err=%v, want ErrImmutablePrincipal", err)
	}
	if err := store.SetMFA(ctx, super.ID, true, "secret"); !errors.Is(err, identity.ErrImmutablePrincipal) {
		t.Fatalf("SetMFA superadmin err=%v, want ErrImmutablePrincipal", err)
	}
	if err := store.SetBackupCodes(ctx, super.ID, []string{"h1"}); !errors.Is(err, identity.ErrImmutablePrincipal) {
		t.Fatalf("SetBackupCodes superadmin err=%v, want ErrImmutablePrincipal", err)
	}

	// 2. Demoting, suspending, or changing email/tenant of superadmin must be blocked.
	demote := *super
	demote.Roles = []string{"developer"}
	if err := store.UpdateUser(ctx, &demote); !errors.Is(err, identity.ErrImmutablePrincipal) {
		t.Fatalf("demoting superadmin err=%v, want ErrImmutablePrincipal", err)
	}
	suspend := *super
	suspend.Status = "suspended"
	if err := store.UpdateUser(ctx, &suspend); !errors.Is(err, identity.ErrImmutablePrincipal) {
		t.Fatalf("suspending superadmin err=%v, want ErrImmutablePrincipal", err)
	}
	retarget := *super
	retarget.Email = "attacker@example.com"
	if err := store.UpdateUser(ctx, &retarget); !errors.Is(err, identity.ErrImmutablePrincipal) {
		t.Fatalf("changing superadmin email err=%v, want ErrImmutablePrincipal", err)
	}

	// 3. Regular user mutations remain allowed.
	if err := store.UpdatePassword(ctx, regular.ID, "new-hash"); err != nil {
		t.Fatalf("UpdatePassword regular user failed: %v", err)
	}
	if err := store.DeleteUser(ctx, regular.ID); err != nil {
		t.Fatalf("DeleteUser regular user failed: %v", err)
	}
}
