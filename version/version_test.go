package version

import "testing"

func TestVersion(t *testing.T) {
	if Version.String() != "0.2.0" {
		t.Fatalf("expected version 0.2.0, got %s", Version.String())
	}
}
