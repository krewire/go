package version

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// Version is a semantic version per https://semver.org/.
// Build metadata is retained but ignored for precedence.
type Version struct {
	Major      int
	Minor      int
	Patch      int
	PreRelease string
	Build      string
}

var versionRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+([0-9A-Za-z.-]+))?$`)

// ParseVersion parses s as a semantic version. Leading "v" is optional.
func ParseVersion(s string) (Version, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Version{}, errs.UsageError("version is required")
	}
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return Version{}, errs.UsageError(fmt.Sprintf("invalid version %q: want MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD]", s))
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	return Version{Major: major, Minor: minor, Patch: patch, PreRelease: m[4], Build: m[5]}, nil
}

// MustParseVersion parses s or panics. Use for constants.
func MustParseVersion(s string) Version {
	v, err := ParseVersion(s)
	if err != nil {
		panic(err)
	}
	return v
}

// String returns the canonical string form without leading "v".
func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.PreRelease != "" {
		s += "-" + v.PreRelease
	}
	if v.Build != "" {
		s += "+" + v.Build
	}
	return s
}

// Tag returns the canonical SemVer Git tag with leading "v" prefix (e.g. "v1.2.3-rc.1").
func (v Version) Tag() string {
	return "v" + v.String()
}

// Canonical release track constants.
const (
	TrackStable       = "stable"
	TrackLTS          = "lts"
	TrackRC           = "rc"
	TrackBeta         = "beta"
	TrackAlpha        = "alpha"
	TrackCanary       = "canary"
	TrackNightly      = "nightly"
	TrackExperimental = "experimental"
	TrackDev          = "dev"
)

// Track returns the release track name derived from the prerelease identifier.
// If PreRelease is empty, it returns TrackStable.
func (v Version) Track() string {
	if v.PreRelease == "" {
		return TrackStable
	}
	pr := strings.ToLower(v.PreRelease)
	switch {
	case strings.HasPrefix(pr, "lts"):
		return TrackLTS
	case strings.HasPrefix(pr, "rc"):
		return TrackRC
	case strings.HasPrefix(pr, "beta"):
		return TrackBeta
	case strings.HasPrefix(pr, "alpha"):
		return TrackAlpha
	case strings.HasPrefix(pr, "canary"):
		return TrackCanary
	case strings.HasPrefix(pr, "nightly"):
		return TrackNightly
	case strings.HasPrefix(pr, "exp"), strings.HasPrefix(pr, "experimental"):
		return TrackExperimental
	case strings.HasPrefix(pr, "dev"):
		return TrackDev
	default:
		return "prerelease"
	}
}

// IsStable reports whether the version represents a stable release (no prerelease identifier).
func (v Version) IsStable() bool {
	return v.PreRelease == ""
}

// IsLTS reports whether the version represents a Long-Term Support release (-lts).
func (v Version) IsLTS() bool {
	return strings.HasPrefix(strings.ToLower(v.PreRelease), "lts")
}

// IsPreRelease reports whether the version is a formal qualification build (alpha, beta, rc).
func (v Version) IsPreRelease() bool {
	t := v.Track()
	return t == TrackAlpha || t == TrackBeta || t == TrackRC
}

// IsCanary reports whether the version is a post-feature or post-phase completion canary checkpoint (-canary.*).
func (v Version) IsCanary() bool {
	return strings.HasPrefix(strings.ToLower(v.PreRelease), "canary")
}

// IsNightly reports whether the version is a daily automated build (-nightly.*).
func (v Version) IsNightly() bool {
	return strings.HasPrefix(strings.ToLower(v.PreRelease), "nightly")
}

// IsExperimental reports whether the version is an unadvertised or hidden experimental feature build (-exp.*).
func (v Version) IsExperimental() bool {
	pr := strings.ToLower(v.PreRelease)
	return strings.HasPrefix(pr, "exp") || strings.HasPrefix(pr, "experimental")
}

// IsDev reports whether the version is a developer start point build (-dev.*).
func (v Version) IsDev() bool {
	return strings.HasPrefix(strings.ToLower(v.PreRelease), "dev")
}

// FormatVersion constructs a Version struct with normalized PreRelease identifier according to the chosen track.
func FormatVersion(major, minor, patch int, track string, iteration ...int) Version {
	iter := 0
	if len(iteration) > 0 {
		iter = iteration[0]
	}
	var pr string
	switch strings.ToLower(strings.TrimSpace(track)) {
	case TrackLTS:
		if iter > 0 {
			pr = fmt.Sprintf("lts.%d", iter)
		} else {
			pr = "lts"
		}
	case TrackStable, "":
		pr = ""
	case TrackRC:
		if iter <= 0 {
			iter = 1
		}
		pr = fmt.Sprintf("rc.%d", iter)
	case TrackBeta:
		if iter <= 0 {
			iter = 1
		}
		pr = fmt.Sprintf("beta.%d", iter)
	case TrackAlpha:
		if iter <= 0 {
			iter = 1
		}
		pr = fmt.Sprintf("alpha.%d", iter)
	case TrackCanary:
		pr = fmt.Sprintf("canary.%d", iter)
	case TrackNightly:
		if iter > 20000000 {
			pr = fmt.Sprintf("nightly.%d", iter)
		} else {
			pr = "nightly"
		}
	case TrackExperimental, "exp":
		if len(iteration) > 0 {
			pr = fmt.Sprintf("exp.%d", iter)
		} else {
			pr = "exp"
		}
	case TrackDev:
		if len(iteration) > 0 {
			pr = fmt.Sprintf("dev.%d", iter)
		} else {
			pr = "dev"
		}
	default:
		pr = track
	}
	return Version{
		Major:      major,
		Minor:      minor,
		Patch:      patch,
		PreRelease: pr,
	}
}

// Compare returns -1 if v < other, 0 if equal, 1 if v > other per semver precedence.
// Build metadata is ignored.
func (v Version) Compare(other Version) int {
	if d := cmpInt(v.Major, other.Major); d != 0 {
		return d
	}
	if d := cmpInt(v.Minor, other.Minor); d != 0 {
		return d
	}
	if d := cmpInt(v.Patch, other.Patch); d != 0 {
		return d
	}
	if v.PreRelease == "" && other.PreRelease != "" {
		return 1
	}
	if v.PreRelease != "" && other.PreRelease == "" {
		return -1
	}
	if v.PreRelease != other.PreRelease {
		return comparePreRelease(v.PreRelease, other.PreRelease)
	}
	return 0
}

// comparePreRelease compares two (non-empty) prerelease strings per semver.org
// §11: identifiers are split on ".", a numeric identifier always has lower
// precedence than an alphanumeric one, two numeric identifiers compare
// numerically, two alphanumeric identifiers compare in ASCII order, and when
// every shared identifier is equal the longer identifier list wins.
func comparePreRelease(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if d := comparePreReleaseIdent(as[i], bs[i]); d != 0 {
			return d
		}
	}
	return cmpInt(len(as), len(bs))
}

func comparePreReleaseIdent(a, b string) int {
	aNum, bNum := isNumericIdent(a), isNumericIdent(b)
	switch {
	case aNum && bNum:
		return compareNumericIdent(a, b)
	case aNum:
		return -1
	case bNum:
		return 1
	default:
		return cmpString(a, b)
	}
}

// isNumericIdent reports whether s is a numeric prerelease identifier (one or
// more ASCII digits). Semver forbids leading zeros; they are tolerated here
// because ParseVersion does not reject them.
func isNumericIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// compareNumericIdent compares two digit-only identifiers numerically without
// overflow: after trimming leading zeros the longer value is larger, and equal
// lengths compare lexicographically.
func compareNumericIdent(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return cmpInt(len(a), len(b))
	}
	return cmpString(a, b)
}

func cmpString(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// Less reports whether v < other.
func (v Version) Less(other Version) bool { return v.Compare(other) < 0 }

// Equal reports whether v == other (ignoring build).
func (v Version) Equal(other Version) bool { return v.Compare(other) == 0 }

// IsCompatible reports whether actual satisfies required per semver caret semantics
// for the Krewire ecosystem: for 0.y.z, minor must match; for >=1.0.0, major must match and actual >= required.
func (v Version) IsCompatible(required Version) bool {
	if required.Major == 0 {
		// 0.y.z: minor must match, patch >= required
		if v.Major != 0 || v.Minor != required.Minor {
			return false
		}
		return v.Compare(required) >= 0
	}
	if v.Major != required.Major {
		return false
	}
	return v.Compare(required) >= 0
}

// CurrentVersion is the kern module's own version. Bump per release.
var CurrentVersion = MustParseVersion("0.4.3")

// CheckEcosystemCompatibility verifies that actual versions satisfy required versions,
// returning the first compatibility error encountered (fail-fast).
func CheckEcosystemCompatibility(required, actual map[string]Version) error {
	for name, req := range required {
		act, ok := actual[name]
		if !ok {
			return fmt.Errorf("module %q is required at %s but is not present", name, req)
		}
		if !act.IsCompatible(req) {
			return fmt.Errorf("module %q version %s is not compatible with required %s", name, act, req)
		}
	}
	return nil
}

// CheckCompatibility checks all consumer requirements against actual versions,
// collecting and returning all compatibility issues.
func CheckCompatibility(actual map[string]Version, reqs map[string]map[string]Version) []error {
	var issues []error
	for consumer, deps := range reqs {
		for dep, required := range deps {
			act, ok := actual[dep]
			if !ok {
				issues = append(issues, fmt.Errorf("%s requires %s@%s but %s is not in workspace", consumer, dep, required, dep))
				continue
			}
			if !act.IsCompatible(required) {
				issues = append(issues, fmt.Errorf("%s requires %s@%s, got %s", consumer, dep, required, act))
			}
		}
	}
	return issues
}
