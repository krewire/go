package version_test

import (
	"testing"

	"github.com/krewire/services/auth/version"
)

func TestVersion(t *testing.T) {
	if version.Version.String() != "0.2.0" {
		t.Errorf("expected version 0.2.0, got %s", version.Version.String())
	}
}
