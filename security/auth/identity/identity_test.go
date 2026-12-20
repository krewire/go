package identity_test

import (
	"context"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

func TestPasswordHashing(t *testing.T) {
	password := "SecretP@ssw0rd!2026"

	hash, err := identity.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	// Verify with correct password
	valid, err := identity.VerifyPassword(password, hash)
	if err != nil || !valid {
		t.Errorf("expected valid password verification, got %v (err: %v)", valid, err)
	}

	// Verify with wrong password
	validWrong, err := identity.VerifyPassword("WrongPassword123!", hash)
	if err != nil || validWrong {
		t.Errorf("expected wrong password to fail, got %v", validWrong)
	}

	// Password shorter than 8 chars must fail
	_, err = identity.HashPassword("short")
	if err == nil {
		t.Error("expected error for short password, got nil")
	}
}

func TestTOTP_GenerationAndVerification(t *testing.T) {
	secret, err := identity.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret failed: %v", err)
	}

	now := time.Now()
	code, err := identity.GenerateCode(secret, now)
	if err != nil {
		t.Fatalf("GenerateCode failed: %v", err)
	}

	if len(code) != 6 {
		t.Errorf("expected 6 digits, got %s", code)
	}

	// Immediate verification
	if !identity.VerifyCode(secret, code, now, 1) {
		t.Error("expected code to verify successfully")
	}

	// Invalid code must fail
	if identity.VerifyCode(secret, "000000", now, 1) && code != "000000" {
		t.Error("expected arbitrary code to fail")
	}

	// Provisioning URI
	uri := identity.ProvisioningURI(secret, "admin@krewire.com", "Krewire")
	if uri == "" || len(uri) < 20 {
		t.Errorf("unexpected provisioning uri: %s", uri)
	}

	// Backup codes
	plain, hashed, err := identity.GenerateBackupCodes(5)
	if err != nil || len(plain) != 5 || len(hashed) != 5 {
		t.Errorf("backup codes failed: %v", err)
	}
}

func TestSessionStore_Operations(t *testing.T) {
	store := identity.NewMemorySessionStore()
	ctx := context.Background()

	sess := &identity.Session{
		ID:        "sess_test_123",
		UserID:    "user_456",
		TenantID:  "tenant_789",
		Roles:     []string{"admin"},
		ExpiresAt: time.Now().Add(1 * time.Hour),
	}

	err := store.Create(ctx, sess)
	if err != nil {
		t.Fatalf("Create session failed: %v", err)
	}

	got, err := store.Get(ctx, "sess_test_123")
	if err != nil || got.UserID != "user_456" {
		t.Fatalf("Get session failed: %v", err)
	}

	// Delete
	_ = store.Delete(ctx, "sess_test_123")
	_, err = store.Get(ctx, "sess_test_123")
	if err == nil {
		t.Error("expected error for deleted session, got nil")
	}
}
