package crypt

import (
	"errors"
	"testing"
	"time"
)

func TestEncrypterRoundTripAndRotation(t *testing.T) {
	oldKey, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	newKey, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	oldEnc, err := NewEncrypter(oldKey)
	if err != nil {
		t.Fatalf("NewEncrypter(old): %v", err)
	}
	token, err := oldEnc.EncryptString("hello-krewire")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}

	// Rotated encrypter with newKey primary and oldKey fallback must decrypt old tokens.
	rotated, err := NewEncrypter(newKey, oldKey)
	if err != nil {
		t.Fatalf("NewEncrypter(rotated): %v", err)
	}
	got, err := rotated.DecryptString(token)
	if err != nil {
		t.Fatalf("DecryptString(rotated): %v", err)
	}
	if got != "hello-krewire" {
		t.Fatalf("got %q, want %q", got, "hello-krewire")
	}

	// Wrong key must fail.
	otherKey, _ := GenerateKey()
	otherEnc, _ := NewEncrypter(otherKey)
	if _, err := otherEnc.DecryptString(token); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("expected ErrInvalidCiphertext, got %v", err)
	}
}

func TestEncryptDecryptJSON(t *testing.T) {
	key, _ := GenerateKey()
	enc, _ := NewEncrypter(key)

	type sessionData struct {
		UserID int    `json:"user_id"`
		Role   string `json:"role"`
	}
	in := sessionData{UserID: 42, Role: "admin"}
	tok, err := EncryptJSON(enc, in)
	if err != nil {
		t.Fatalf("EncryptJSON: %v", err)
	}
	out, err := DecryptJSON[sessionData](enc, tok)
	if err != nil {
		t.Fatalf("DecryptJSON: %v", err)
	}
	if out != in {
		t.Fatalf("got %+v, want %+v", out, in)
	}
}

func TestSignerAndTTL(t *testing.T) {
	s1 := []byte("0123456789abcdef")
	s2 := []byte("fedcba9876543210")

	oldSigner, err := NewSigner(s1)
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	tok := oldSigner.Sign([]byte("payload"))

	rotated, err := NewSigner(s2, s1)
	if err != nil {
		t.Fatalf("NewSigner(rotated): %v", err)
	}
	got, err := rotated.Verify(tok)
	if err != nil || string(got) != "payload" {
		t.Fatalf("Verify(rotated) = %q, %v", got, err)
	}

	// Tampered token fails.
	if _, err := rotated.Verify(tok + "x"); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}

	// TTL check using deterministic clock.
	now := time.Unix(1000, 0)
	rotated.now = func() time.Time { return now }
	ttlTok := rotated.SignWithTTL([]byte("ephemeral"), 10*time.Second)

	if got, err := rotated.VerifyWithTTL(ttlTok); err != nil || string(got) != "ephemeral" {
		t.Fatalf("VerifyWithTTL before expiry = %q, %v", got, err)
	}
	now = now.Add(11 * time.Second)
	if _, err := rotated.VerifyWithTTL(ttlTok); !errors.Is(err, ErrExpired) {
		t.Fatalf("expected ErrExpired, got %v", err)
	}
}
