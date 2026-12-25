package security_test

import (
	"testing"

	"pkg.krewire.com/go/security"
)

func TestUnifiedSecurity(t *testing.T) {
	key, err := security.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	enc, err := security.NewEncrypter(key)
	if err != nil {
		t.Fatalf("NewEncrypter: %v", err)
	}
	tok, err := security.EncryptJSON(enc, map[string]string{"ok": "yes"})
	if err != nil {
		t.Fatalf("EncryptJSON: %v", err)
	}
	out, err := security.DecryptJSON[map[string]string](enc, tok)
	if err != nil || out["ok"] != "yes" {
		t.Fatalf("DecryptJSON: %v %+v", err, out)
	}
}
