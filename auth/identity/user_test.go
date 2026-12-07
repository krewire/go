package identity

import (
	"context"
	"testing"
	"time"
)

func TestMemoryUserStore_Lifecycle(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryUserStore()

	hash, _ := HashPassword("SuperSecret123!")
	u := &User{
		TenantID:     "ten_demo",
		Email:        "user@krewire.com",
		Name:         "John Krewire",
		PasswordHash: hash,
	}

	err := store.CreateUser(ctx, u)
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	// Duplicate email must fail
	err = store.CreateUser(ctx, &User{Email: "User@Krewire.com"})
	if err != ErrUserAlreadyExists {
		t.Fatalf("expected ErrUserAlreadyExists, got %v", err)
	}

	// Fetch by email
	found, err := store.GetUserByEmail(ctx, "USER@krewire.com")
	if err != nil {
		t.Fatalf("failed to get user: %v", err)
	}
	if found.Name != "John Krewire" {
		t.Fatalf("expected name 'John Krewire', got %s", found.Name)
	}

	// Update password
	newHash, _ := HashPassword("AnotherSecret999!")
	err = store.UpdatePassword(ctx, found.ID, newHash)
	if err != nil {
		t.Fatalf("failed to update password: %v", err)
	}

	updated, _ := store.GetUserByID(ctx, found.ID)
	if updated.PasswordHash != newHash {
		t.Fatalf("password hash was not updated")
	}

	// Set MFA
	err = store.SetMFA(ctx, found.ID, true, "JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("failed to set MFA: %v", err)
	}

	mfaUser, _ := store.GetUserByID(ctx, found.ID)
	if !mfaUser.MFAEnabled || mfaUser.MFASecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("MFA settings failed to persist")
	}
}

func TestResetTokenStore_Lifecycle(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResetTokenStore()

	rawToken, err := store.CreateToken(ctx, "usr_123", "alice@example.com", 1*time.Hour)
	if err != nil {
		t.Fatalf("failed to create reset token: %v", err)
	}
	if rawToken == "" {
		t.Fatalf("token must not be empty")
	}

	// Verify token
	tok, err := store.VerifyToken(ctx, rawToken)
	if err != nil {
		t.Fatalf("failed to verify token: %v", err)
	}
	if tok.UserID != "usr_123" || tok.Email != "alice@example.com" {
		t.Fatalf("unexpected token payload: %+v", tok)
	}

	// Invalid token check
	_, err = store.VerifyToken(ctx, "invalid-random-token")
	if err != ErrResetTokenInvalid {
		t.Fatalf("expected ErrResetTokenInvalid, got %v", err)
	}

	// Consume token
	consumed, err := store.ConsumeToken(ctx, rawToken)
	if err != nil {
		t.Fatalf("failed to consume token: %v", err)
	}
	if !consumed.Used {
		t.Fatalf("expected consumed.Used == true")
	}

	// Reusing token must fail
	_, err = store.ConsumeToken(ctx, rawToken)
	if err != ErrResetTokenUsed {
		t.Fatalf("expected ErrResetTokenUsed on reused token, got %v", err)
	}
}
