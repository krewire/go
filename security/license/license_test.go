package license_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/security/license"
)

func TestLicenseLifecycleAndTierMiddleware(t *testing.T) {
	appKey, signingKey, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	lic, err := license.Sign("app@krewire.com", license.TierPro, signingKey)
	if err != nil {
		t.Fatal(err)
	}

	// Unlicensed gracefully defaults to Free tier (zero SPOF).
	free := license.Evaluate("", appKey, "")
	if free.Licensed || free.Tier != license.TierFree || free.Allows(license.TierPro) {
		t.Fatalf("unexpected free posture: %+v", free)
	}

	// Valid Pro license unlocks Pro routes, blocks Enterprise routes.
	pro := license.Evaluate("app@krewire.com", appKey, lic)
	if !pro.Licensed || pro.Tier != license.TierPro || !pro.Allows(license.TierPro) || pro.Allows(license.TierEnterprise) {
		t.Fatalf("unexpected pro posture: %+v", pro)
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	recPro := httptest.NewRecorder()
	license.RequireTier(pro, license.TierPro)(okHandler).ServeHTTP(recPro, httptest.NewRequest(http.MethodGet, "/", nil))
	if recPro.Code != http.StatusOK {
		t.Fatalf("Pro route got %d, want 200", recPro.Code)
	}

	recEnt := httptest.NewRecorder()
	license.RequireTier(pro, license.TierEnterprise)(okHandler).ServeHTTP(recEnt, httptest.NewRequest(http.MethodGet, "/", nil))
	if recEnt.Code != http.StatusPaymentRequired {
		t.Fatalf("Enterprise route with Pro license got %d, want 402", recEnt.Code)
	}
}

func TestSplitAndCombineSigningKey(t *testing.T) {
	appKey, signingKey, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	shares, err := license.SplitSigningKey(signingKey, 3)
	if err != nil {
		t.Fatal(err)
	}
	reconstructed, err := license.CombineSigningKeyShares(shares)
	if err != nil {
		t.Fatal(err)
	}
	if reconstructed != signingKey {
		t.Fatal("reconstructed key mismatch")
	}
	lic, err := license.Sign("root@krewire.com", license.TierPlatform, reconstructed)
	if err != nil {
		t.Fatal(err)
	}
	if claims, ok := license.Verify("root@krewire.com", appKey, lic); !ok || claims.Tier != license.TierPlatform {
		t.Fatalf("Verify failed: ok=%v claims=%+v", ok, claims)
	}
}
