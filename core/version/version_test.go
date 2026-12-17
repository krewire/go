package version

import "testing"

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in   string
		want Version
		ok   bool
	}{
		{"0.2.0", Version{Major: 0, Minor: 2, Patch: 0}, true},
		{"v0.5.1", Version{Major: 0, Minor: 5, Patch: 1}, true},
		{"1.2.3-alpha+build", Version{Major: 1, Minor: 2, Patch: 3, PreRelease: "alpha", Build: "build"}, true},
		{"", Version{}, false},
		{"bad", Version{}, false},
		{"1.2", Version{}, false},
	}
	for _, c := range cases {
		got, err := ParseVersion(c.in)
		if c.ok && err != nil {
			t.Errorf("ParseVersion(%q) error = %v, want nil", c.in, err)
		}
		if !c.ok && err == nil {
			t.Errorf("ParseVersion(%q) succeeded, want error", c.in)
		}
		if c.ok && got != c.want {
			t.Errorf("ParseVersion(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestVersionString(t *testing.T) {
	v := MustParseVersion("0.2.0")
	if s := v.String(); s != "0.2.0" {
		t.Errorf("String() = %q, want 0.2.0", s)
	}
	v2 := MustParseVersion("1.0.0-alpha+001")
	if s := v2.String(); s != "1.0.0-alpha+001" {
		t.Errorf("String() = %q, want 1.0.0-alpha+001", s)
	}
}

func TestVersionCompare(t *testing.T) {
	a := MustParseVersion("0.2.0")
	b := MustParseVersion("0.1.0")
	if a.Compare(b) <= 0 {
		t.Error("0.2.0 should be > 0.1.0")
	}
	if b.Compare(a) >= 0 {
		t.Error("0.1.0 should be < 0.2.0")
	}
	c := MustParseVersion("0.2.0")
	if a.Compare(c) != 0 {
		t.Error("0.2.0 == 0.2.0 should be 0")
	}
	// Pre-release has lower precedence
	pre := MustParseVersion("1.0.0-alpha")
	rel := MustParseVersion("1.0.0")
	if pre.Compare(rel) >= 0 {
		t.Error("1.0.0-alpha should be < 1.0.0")
	}
}

func TestIsCompatible(t *testing.T) {
	// 0.y.z: minor must match
	req := MustParseVersion("0.1.0")
	if !MustParseVersion("0.1.5").IsCompatible(req) {
		t.Error("0.1.5 should be compatible with 0.1.0")
	}
	if MustParseVersion("0.2.0").IsCompatible(req) {
		t.Error("0.2.0 should not be compatible with 0.1.0 (minor mismatch for 0.y.z)")
	}
	// >=1.0.0: major must match
	req1 := MustParseVersion("1.2.0")
	if !MustParseVersion("1.5.0").IsCompatible(req1) {
		t.Error("1.5.0 should be compatible with 1.2.0")
	}
	if MustParseVersion("2.0.0").IsCompatible(req1) {
		t.Error("2.0.0 should not be compatible with 1.2.0")
	}
	if MustParseVersion("1.1.0").IsCompatible(req1) {
		t.Error("1.1.0 should not be compatible with 1.2.0 (actual < required)")
	}
}

// Prerelease precedence per semver.org §11: identifier-wise, numeric compared
// numerically, numeric always lower than alphanumeric, build metadata ignored.
func TestVersionComparePreRelease(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1}, // shorter identifier list is lower
		{"1.0.0-alpha.1", "1.0.0-alpha", 1},
		{"1.0.0-alpha.2", "1.0.0-alpha.10", -1}, // numeric, not lexicographic
		{"1.0.0-alpha.10", "1.0.0-alpha.2", 1},
		{"1.0.0-2", "1.0.0-10", -1},
		{"1.0.0-alpha.beta", "1.0.0-alpha.1", 1}, // alphanumeric > numeric
		{"1.0.0-rc.1", "1.0.0", -1},              // prerelease < release
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-alpha+001", "1.0.0-alpha+002", 0}, // build metadata ignored
	}
	for _, c := range cases {
		a, b := MustParseVersion(c.a), MustParseVersion(c.b)
		if got := a.Compare(b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := b.Compare(a); got != -c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

// The kernel's own version literal must round-trip, so the init-time
// MustParseVersion panic can never fire in a released build.
func TestVersionLiterals(t *testing.T) {
	if _, err := ParseVersion(CurrentVersion.String()); err != nil {
		t.Fatalf("CurrentVersion %q does not round-trip: %v", CurrentVersion.String(), err)
	}
}

func TestCheckCompatibility(t *testing.T) {
	actual := map[string]Version{
		"core": MustParseVersion("0.1.2"),
		"krew": MustParseVersion("0.1.0"),
		"kiw":  MustParseVersion("0.1.0"),
	}

	// Case 1: All satisfied
	reqsGood := map[string]map[string]Version{
		"kiw": {
			"core": MustParseVersion("0.1.0"),
			"krew": MustParseVersion("0.1.0"),
		},
	}
	if issues := CheckCompatibility(actual, reqsGood); len(issues) > 0 {
		t.Fatalf("CheckCompatibility returned unexpected issues: %v", issues)
	}
	if err := CheckEcosystemCompatibility(reqsGood["kiw"], actual); err != nil {
		t.Fatalf("CheckEcosystemCompatibility returned unexpected error: %v", err)
	}

	// Case 2: Incompatible version (minor mismatch in 0.x)
	reqsBad := map[string]map[string]Version{
		"kiw": {
			"core": MustParseVersion("0.2.0"),
		},
	}
	if issues := CheckCompatibility(actual, reqsBad); len(issues) != 1 {
		t.Fatalf("CheckCompatibility expected 1 issue, got: %v", issues)
	}
	if err := CheckEcosystemCompatibility(reqsBad["kiw"], actual); err == nil {
		t.Fatal("CheckEcosystemCompatibility expected error, got nil")
	}

	// Case 3: Missing dependency
	reqsMissing := map[string]map[string]Version{
		"kiw": {
			"unknown": MustParseVersion("1.0.0"),
		},
	}
	if issues := CheckCompatibility(actual, reqsMissing); len(issues) != 1 {
		t.Fatalf("CheckCompatibility expected 1 missing issue, got: %v", issues)
	}
	if err := CheckEcosystemCompatibility(reqsMissing["kiw"], actual); err == nil {
		t.Fatal("CheckEcosystemCompatibility expected missing module error, got nil")
	}
}

func TestVersion_MustParsePanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected MustParseVersion to panic on invalid input")
		}
	}()
	MustParseVersion("invalid-version")
}

func TestVersion_LessAndEqual(t *testing.T) {
	v1 := MustParseVersion("1.0.0")
	v2 := MustParseVersion("2.0.0")
	v1Clone := MustParseVersion("1.0.0")

	if !v1.Less(v2) {
		t.Errorf("expected v1.Less(v2) == true")
	}
	if v2.Less(v1) {
		t.Errorf("expected v2.Less(v1) == false")
	}
	if !v1.Equal(v1Clone) {
		t.Errorf("expected v1.Equal(v1Clone) == true")
	}
	if v1.Equal(v2) {
		t.Errorf("expected v1.Equal(v2) == false")
	}

	// Numeric prerelease comparisons of differing lengths
	vPre1 := MustParseVersion("1.0.0-1")
	vPre2 := MustParseVersion("1.0.0-10")
	vPre3 := MustParseVersion("1.0.0-2")
	if !vPre1.Less(vPre2) {
		t.Errorf("expected 1.0.0-1 < 1.0.0-10")
	}
	if !vPre1.Less(vPre3) {
		t.Errorf("expected 1.0.0-1 < 1.0.0-2")
	}
	if vPre2.Less(vPre1) {
		t.Errorf("expected 1.0.0-10 not < 1.0.0-1")
	}

	// Minor and patch comparisons
	vPatch1 := MustParseVersion("1.0.1")
	vPatch2 := MustParseVersion("1.0.2")
	if !vPatch1.Less(vPatch2) {
		t.Errorf("expected 1.0.1 < 1.0.2")
	}
}

func TestVersion_TracksAndTags(t *testing.T) {
	cases := []struct {
		str          string
		wantTag      string
		wantTrack    string
		isStable     bool
		isLTS        bool
		isPreRelease bool
		isCanary     bool
		isNightly    bool
		isExp        bool
		isDev        bool
	}{
		{"1.0.0", "v1.0.0", TrackStable, true, false, false, false, false, false, false},
		{"0.1.0-lts", "v0.1.0-lts", TrackLTS, false, true, false, false, false, false, false},
		{"0.1.0-lts.1", "v0.1.0-lts.1", TrackLTS, false, true, false, false, false, false, false},
		{"0.2.0-rc.1", "v0.2.0-rc.1", TrackRC, false, false, true, false, false, false, false},
		{"0.2.0-beta.2", "v0.2.0-beta.2", TrackBeta, false, false, true, false, false, false, false},
		{"0.2.0-alpha.1", "v0.2.0-alpha.1", TrackAlpha, false, false, true, false, false, false, false},
		{"0.2.0-canary.0", "v0.2.0-canary.0", TrackCanary, false, false, false, true, false, false, false},
		{"0.2.0-nightly.20261129", "v0.2.0-nightly.20261129", TrackNightly, false, false, false, false, true, false, false},
		{"0.2.0-exp.1", "v0.2.0-exp.1", TrackExperimental, false, false, false, false, false, true, false},
		{"0.2.0-experimental", "v0.2.0-experimental", TrackExperimental, false, false, false, false, false, true, false},
		{"0.2.0-dev.0", "v0.2.0-dev.0", TrackDev, false, false, false, false, false, false, true},
		{"0.2.0-dev", "v0.2.0-dev", TrackDev, false, false, false, false, false, false, true},
	}

	for _, c := range cases {
		v := MustParseVersion(c.str)
		if got := v.Tag(); got != c.wantTag {
			t.Errorf("%s: Tag() = %q, want %q", c.str, got, c.wantTag)
		}
		if got := v.Track(); got != c.wantTrack {
			t.Errorf("%s: Track() = %q, want %q", c.str, got, c.wantTrack)
		}
		if got := v.IsStable(); got != c.isStable {
			t.Errorf("%s: IsStable() = %v, want %v", c.str, got, c.isStable)
		}
		if got := v.IsLTS(); got != c.isLTS {
			t.Errorf("%s: IsLTS() = %v, want %v", c.str, got, c.isLTS)
		}
		if got := v.IsPreRelease(); got != c.isPreRelease {
			t.Errorf("%s: IsPreRelease() = %v, want %v", c.str, got, c.isPreRelease)
		}
		if got := v.IsCanary(); got != c.isCanary {
			t.Errorf("%s: IsCanary() = %v, want %v", c.str, got, c.isCanary)
		}
		if got := v.IsNightly(); got != c.isNightly {
			t.Errorf("%s: IsNightly() = %v, want %v", c.str, got, c.isNightly)
		}
		if got := v.IsExperimental(); got != c.isExp {
			t.Errorf("%s: IsExperimental() = %v, want %v", c.str, got, c.isExp)
		}
		if got := v.IsDev(); got != c.isDev {
			t.Errorf("%s: IsDev() = %v, want %v", c.str, got, c.isDev)
		}
	}

	// Test FormatVersion
	fStable := FormatVersion(1, 2, 3, TrackStable)
	if fStable.String() != "1.2.3" || !fStable.IsStable() {
		t.Errorf("FormatVersion(stable) = %s", fStable)
	}

	fLTS := FormatVersion(2, 0, 0, TrackLTS)
	if fLTS.Tag() != "v2.0.0-lts" || !fLTS.IsLTS() {
		t.Errorf("FormatVersion(lts) = %s", fLTS.Tag())
	}

	fCanary := FormatVersion(0, 2, 0, TrackCanary, 3)
	if fCanary.Tag() != "v0.2.0-canary.3" || !fCanary.IsCanary() {
		t.Errorf("FormatVersion(canary) = %s", fCanary.Tag())
	}

	fNightly := FormatVersion(0, 3, 0, TrackNightly, 20261129)
	if fNightly.Tag() != "v0.3.0-nightly.20261129" || !fNightly.IsNightly() {
		t.Errorf("FormatVersion(nightly) = %s", fNightly.Tag())
	}

	fExp := FormatVersion(0, 2, 0, TrackExperimental, 1)
	if fExp.Tag() != "v0.2.0-exp.1" || !fExp.IsExperimental() {
		t.Errorf("FormatVersion(exp) = %s", fExp.Tag())
	}

	fDev := FormatVersion(0, 2, 0, TrackDev, 0)
	if fDev.Tag() != "v0.2.0-dev.0" || !fDev.IsDev() {
		t.Errorf("FormatVersion(dev) = %s", fDev.Tag())
	}
}
