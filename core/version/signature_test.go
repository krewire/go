package version

import (
	"testing"
)

func TestBuildSignature(t *testing.T) {
	if got := BuildSignature(); got != "Built with Krewire" {
		t.Errorf("BuildSignature() = %q, want %q", got, "Built with Krewire")
	}

	old := Signature
	defer func() { Signature = old }()

	Signature = "custom-signature"
	if got := BuildSignature(); got != "custom-signature" {
		t.Errorf("BuildSignature() after override = %q, want %q", got, "custom-signature")
	}
}
