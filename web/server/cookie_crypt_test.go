package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/security/crypto"
)

func TestSignedAndEncryptedCookies(t *testing.T) {
	signer, err := crypt.NewSigner([]byte("super-secret-signing-key-1234"))
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	key, err := crypt.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	enc, err := crypt.NewEncrypter(key)
	if err != nil {
		t.Fatalf("NewEncrypter: %v", err)
	}

	rec := httptest.NewRecorder()
	SignedCookie("sig_test", "user-42", signer).Write(rec)
	encBuilder, err := EncryptedCookie("enc_test", "secret-token", enc)
	if err != nil {
		t.Fatalf("EncryptedCookie: %v", err)
	}
	encBuilder.Write(rec)

	res := rec.Result()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range res.Cookies() {
		req.AddCookie(c)
	}
	wrapped := &Request{Request: req}

	gotSig, err := wrapped.ReadSignedCookie("sig_test", signer)
	if err != nil || gotSig != "user-42" {
		t.Fatalf("ReadSignedCookie = %q, %v", gotSig, err)
	}
	gotEnc, err := wrapped.ReadEncryptedCookie("enc_test", enc)
	if err != nil || gotEnc != "secret-token" {
		t.Fatalf("ReadEncryptedCookie = %q, %v", gotEnc, err)
	}
}

// TestSignedAndEncryptedCookiesRejectForgery guards the security properties of
// the cookie helpers: values signed or encrypted under one key must not be
// accepted after tampering or under a different key, and a missing cookie is
// reported as http.ErrNoCookie (krewire/go#856).
func TestSignedAndEncryptedCookiesRejectForgery(t *testing.T) {
	signer, err := crypt.NewSigner([]byte("super-secret-signing-key-1234"))
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	otherSigner, err := crypt.NewSigner([]byte("another-secret-signing-key-99"))
	if err != nil {
		t.Fatalf("NewSigner(other): %v", err)
	}
	key, err := crypt.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	enc, err := crypt.NewEncrypter(key)
	if err != nil {
		t.Fatalf("NewEncrypter: %v", err)
	}
	otherKey, err := crypt.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey(other): %v", err)
	}
	otherEnc, err := crypt.NewEncrypter(otherKey)
	if err != nil {
		t.Fatalf("NewEncrypter(other): %v", err)
	}

	rec := httptest.NewRecorder()
	SignedCookie("sig_test", "user-42", signer).Write(rec)
	encBuilder, err := EncryptedCookie("enc_test", "secret-token", enc)
	if err != nil {
		t.Fatalf("EncryptedCookie: %v", err)
	}
	encBuilder.Write(rec)

	values := map[string]string{}
	for _, c := range rec.Result().Cookies() {
		if !c.HttpOnly {
			t.Errorf("cookie %q is not HttpOnly", c.Name)
		}
		values[c.Name] = c.Value
	}
	if values["sig_test"] == "" || values["enc_test"] == "" {
		t.Fatalf("expected both cookies to be set, got %v", values)
	}
	if values["enc_test"] == "secret-token" {
		t.Fatalf("encrypted cookie leaks plaintext value")
	}

	request := func(cookies map[string]string) *Request {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		for name, v := range cookies {
			req.AddCookie(&http.Cookie{Name: name, Value: v})
		}
		return &Request{Request: req}
	}
	tamper := func(v string) string {
		b := []byte(v)
		i := len(b) / 2
		if b[i] == 'A' {
			b[i] = 'B'
		} else {
			b[i] = 'A'
		}
		return string(b)
	}

	if _, err := request(nil).ReadSignedCookie("sig_test", signer); !errors.Is(err, http.ErrNoCookie) {
		t.Errorf("ReadSignedCookie(missing) err = %v, want http.ErrNoCookie", err)
	}
	if _, err := request(nil).ReadEncryptedCookie("enc_test", enc); !errors.Is(err, http.ErrNoCookie) {
		t.Errorf("ReadEncryptedCookie(missing) err = %v, want http.ErrNoCookie", err)
	}

	forged := request(map[string]string{
		"sig_test": tamper(values["sig_test"]),
		"enc_test": tamper(values["enc_test"]),
	})
	if got, err := forged.ReadSignedCookie("sig_test", signer); err == nil {
		t.Errorf("ReadSignedCookie accepted a tampered value: %q", got)
	}
	if got, err := forged.ReadEncryptedCookie("enc_test", enc); err == nil {
		t.Errorf("ReadEncryptedCookie accepted a tampered value: %q", got)
	}

	genuine := request(values)
	if got, err := genuine.ReadSignedCookie("sig_test", otherSigner); err == nil {
		t.Errorf("ReadSignedCookie accepted a value signed with another key: %q", got)
	}
	if got, err := genuine.ReadEncryptedCookie("enc_test", otherEnc); err == nil {
		t.Errorf("ReadEncryptedCookie accepted a value encrypted with another key: %q", got)
	}
}
