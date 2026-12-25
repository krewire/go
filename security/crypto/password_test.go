package crypt

import "testing"

func TestHashAndVerifyPassword(t *testing.T) {
	h, err := HashPassword("s3cr3t-passphrase!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(h, "s3cr3t-passphrase!") {
		t.Fatal("expected VerifyPassword to succeed")
	}
	if VerifyPassword(h, "wrong-password") {
		t.Fatal("expected VerifyPassword to reject wrong password")
	}
	if VerifyPassword("malformed", "s3cr3t-passphrase!") {
		t.Fatal("expected VerifyPassword to reject malformed hash")
	}
	tok, err := RandomToken(32)
	if err != nil || len(tok) < 40 {
		t.Fatalf("RandomToken: len=%d err=%v", len(tok), err)
	}
}
