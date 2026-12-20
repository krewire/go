package compliance

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"

	"pkg.krewire.com/go/security/auth/audit"
)

func TestCompliance_AES256Encryption(t *testing.T) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)

	pii := "NIK: 3171012345670001, Nama: Budi Santoso, HP: 081234567890"

	// 1. Encrypt PII
	encrypted, err := EncryptPII(pii, key)
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	if encrypted == pii {
		t.Errorf("ciphertext must not match plaintext")
	}

	// 2. Decrypt PII
	decrypted, err := DecryptPII(encrypted, key)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	if decrypted != pii {
		t.Errorf("expected %q, got %q", pii, decrypted)
	}

	// 3. Tampered ciphertext must fail authentication
	tampered := "AAAA" + encrypted[4:]
	_, errTampered := DecryptPII(tampered, key)
	if errTampered == nil {
		t.Errorf("expected decryption to fail on tampered ciphertext")
	}
}

func TestCompliance_DataResidency(t *testing.T) {
	// Allowed Indonesian regions -> nil error
	validRegions := []string{"id", "ID-JKT", "jakarta", "ap-southeast-3", "indonesia"}
	for _, reg := range validRegions {
		if err := EnforceDataResidency(reg); err != nil {
			t.Errorf("expected region %q to be allowed, got error %v", reg, err)
		}
	}

	// Foreign regions -> ErrDataResidencyViolation
	invalidRegions := []string{"us-east-1", "eu-central-1", "ap-northeast-1", "singapore"}
	for _, reg := range invalidRegions {
		err := EnforceDataResidency(reg)
		if !errors.Is(err, ErrDataResidencyViolation) {
			t.Errorf("expected ErrDataResidencyViolation for region %q, got %v", reg, err)
		}
	}
}

func TestCompliance_AuditLogging(t *testing.T) {
	ctx := context.Background()
	ledger := audit.NewMemoryLedger()

	err := AuditDataSubjectAccess(ctx, ledger, "admin_user_01", "subject_user_99", "Customer support verification", true)
	if err != nil {
		t.Fatalf("failed to record access event: %v", err)
	}

	events, err := ledger.Query(ctx, audit.Filter{
		Action: "pdp.data_access",
	})
	if err != nil {
		t.Fatalf("failed to query audit events: %v", err)
	}

	if len(events) != 1 {
		t.Fatalf("expected 1 audit event, got %d", len(events))
	}
	ev := events[0]
	if ev.TargetID != "subject_user_99" {
		t.Errorf("expected target subject_user_99, got %s", ev.TargetID)
	}
	if ev.Status != "success" {
		t.Errorf("expected status success, got %s", ev.Status)
	}
}
