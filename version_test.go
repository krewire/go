package auth_test

import (
	"testing"

	"github.com/krewire/auth"
)

func TestVersion(t *testing.T) {
	if auth.Version.String() != "0.2.0" {
		t.Errorf("expected version 0.2.0, got %s", auth.Version.String())
	}
}
