package license_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
	if free.Licensed || free.Tier != license.TierFree || free.Allows(license.TierPro) || free.Allows(license.TierTeam) || free.Allows("unknown-tier") {
		t.Fatalf("unexpected free posture: %+v", free)
	}

	// Valid Pro license unlocks Pro routes, blocks Team & Enterprise routes.
	pro := license.Evaluate("app@krewire.com", appKey, lic)
	if !pro.Licensed || pro.Tier != license.TierPro || !pro.Allows(license.TierPro) || pro.Allows(license.TierTeam) || pro.Allows(license.TierEnterprise) {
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

	// Team tier sits between Pro and Enterprise.
	teamLic, err := license.Sign("team@krewire.com", license.TierTeam, signingKey)
	if err != nil {
		t.Fatal(err)
	}
	team := license.Evaluate("team@krewire.com", appKey, teamLic)
	if !team.Allows(license.TierPro) || !team.Allows(license.TierTeam) || team.Allows(license.TierEnterprise) {
		t.Fatalf("unexpected team posture: %+v", team)
	}
}

func TestLicenseExpirationFeaturesAndEnvSubject(t *testing.T) {
	appKey, signingKey, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	// Expired license falls back to Free tier with Expired=true.
	expiredLic, err := license.SignWithOptions(license.SignOptions{
		ID:        "lic_exp_1",
		Subject:   "app@krewire.com",
		Tier:      license.TierEnterprise,
		ExpiresAt: time.Now().UTC().Add(-time.Hour).Unix(),
		Features:  []string{"sso"},
	}, signingKey)
	if err != nil {
		t.Fatal(err)
	}
	expPosture := license.Evaluate("app@krewire.com", appKey, expiredLic)
	if expPosture.Licensed || !expPosture.Expired || expPosture.Tier != license.TierFree || expPosture.Allows(license.TierPro) || expPosture.HasFeature("sso") {
		t.Fatalf("unexpected expired posture: %+v", expPosture)
	}

	// Active license with features and subject binding via env.
	activeLic, err := license.SignWithOptions(license.SignOptions{
		ID:        "lic_act_1",
		Subject:   "tenant-a.krewire.com",
		Tier:      license.TierTeam,
		ExpiresAt: time.Now().UTC().Add(time.Hour).Unix(),
		Features:  []string{"sso", "audit-export"},
	}, signingKey)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("APP_KEY", appKey)
	t.Setenv("KREWIRE_LICENSE_KEY", activeLic)
	t.Setenv("KREWIRE_LICENSE_SUBJECT", "tenant-b.krewire.com")
	if mismatch := license.EvaluateFromEnv(); mismatch.Licensed || mismatch.Tier != license.TierFree {
		t.Fatalf("expected subject mismatch to fall back to free, got %+v", mismatch)
	}

	t.Setenv("KREWIRE_LICENSE_SUBJECT", "tenant-a.krewire.com")
	matched := license.EvaluateFromEnv()
	if !matched.Licensed || matched.Tier != license.TierTeam || !matched.HasFeature("sso") || matched.HasFeature("billing") {
		t.Fatalf("unexpected matched posture: %+v", matched)
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	recFeat := httptest.NewRecorder()
	license.RequireFeature(matched, "sso")(okHandler).ServeHTTP(recFeat, httptest.NewRequest(http.MethodGet, "/", nil))
	if recFeat.Code != http.StatusOK {
		t.Fatalf("RequireFeature allowed got %d, want 200", recFeat.Code)
	}
	recDeny := httptest.NewRecorder()
	license.RequireFeature(matched, "billing")(okHandler).ServeHTTP(recDeny, httptest.NewRequest(http.MethodGet, "/", nil))
	if recDeny.Code != http.StatusPaymentRequired {
		t.Fatalf("RequireFeature denied got %d, want 402", recDeny.Code)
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
