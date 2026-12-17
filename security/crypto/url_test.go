package crypt

import (
	"testing"
	"time"
)

func TestSignedAndTemporaryURL(t *testing.T) {
	now := time.Unix(1000, 0)
	signer, err := NewSigner([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	signer.now = func() time.Time { return now }

	signed, err := signer.SignURL("https://krewire.com/verify?user=42")
	if err != nil {
		t.Fatalf("SignURL: %v", err)
	}
	if ok, err := signer.VerifyURL(signed); err != nil || !ok {
		t.Fatalf("VerifyURL = (%v, %v)", ok, err)
	}
	if ok, _ := signer.VerifyURL(signed + "&tamper=1"); ok {
		t.Fatal("expected tampered URL to fail verification")
	}

	temp, err := signer.TemporarySignedURL("https://krewire.com/download/1", 30*time.Second)
	if err != nil {
		t.Fatalf("TemporarySignedURL: %v", err)
	}
	if ok, _ := signer.VerifyURL(temp); !ok {
		t.Fatal("expected temporary URL to verify before expiry")
	}
	now = now.Add(31 * time.Second)
	if ok, _ := signer.VerifyURL(temp); ok {
		t.Fatal("expected temporary URL to fail after expiry")
	}
}
