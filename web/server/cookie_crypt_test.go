package web

import (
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
