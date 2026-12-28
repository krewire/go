package env_test

import (
	"errors"
	"testing"

	"pkg.krewire.com/go/core/env"
)

func TestRequireAppKeyAndDeriveSecret(t *testing.T) {
	t.Setenv("APP_KEY", "")
	if _, err := env.RequireAppKey(); !errors.Is(err, env.ErrMissingAppKey) {
		t.Fatalf("RequireAppKey empty err=%v, want ErrMissingAppKey", err)
	}

	key := "base64:sbAfyFzxbLvmNazBIc/tUtJSJGbaKocI3V17R5V9IHE="
	t.Setenv("APP_KEY", key)
	got, err := env.RequireAppKey()
	if err != nil || got != key {
		t.Fatalf("RequireAppKey() = %q, %v", got, err)
	}

	s1, err := env.DeriveAppSecret(key, "session")
	if err != nil {
		t.Fatalf("DeriveAppSecret: %v", err)
	}
	s2, err := env.DeriveAppSecret(key, "csrf")
	if err != nil {
		t.Fatalf("DeriveAppSecret csrf: %v", err)
	}
	if s1 == s2 {
		t.Fatal("derived secrets for distinct purposes must differ")
	}

	fp, err := env.AppFingerprint(key)
	if err != nil || len(fp) != 16 {
		t.Fatalf("AppFingerprint = %q, %v", fp, err)
	}
}
