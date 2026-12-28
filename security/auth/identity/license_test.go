package identity_test

import (
	"testing"

	"pkg.krewire.com/go/security/auth/identity"
)

func TestSplitAndCombineSigningKey(t *testing.T) {
	appKey, signingKey, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	shares, err := identity.SplitSigningKey(signingKey, 3)
	if err != nil {
		t.Fatalf("SplitSigningKey: %v", err)
	}
	if len(shares) != 3 {
		t.Fatalf("got %d shares, want 3", len(shares))
	}

	reconstructed, err := identity.CombineSigningKeyShares(shares)
	if err != nil {
		t.Fatalf("CombineSigningKeyShares: %v", err)
	}
	if reconstructed != signingKey {
		t.Fatal("reconstructed signing key does not match original")
	}

	// Sign with reconstructed key and verify against public APP_KEY.
	lic, err := identity.SignLicense("root@krewire.com", identity.TierPlatform, reconstructed)
	if err != nil {
		t.Fatalf("SignLicense: %v", err)
	}
	if claims, ok := identity.VerifyLicense("root@krewire.com", appKey, lic); !ok || claims.Tier != identity.TierPlatform {
		t.Fatalf("VerifyLicense failed: ok=%v claims=%+v", ok, claims)
	}
}
