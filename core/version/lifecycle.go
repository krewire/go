package version

import (
	"fmt"
	"runtime"
	"strings"
	"time"
)

// SupportStatus describes the lifecycle support state of a release line.
type SupportStatus string

const (
	// StatusActive indicates the current actively developed and supported release line.
	StatusActive SupportStatus = "active"
	// StatusMaintenance indicates a line receiving bug and security fixes only.
	StatusMaintenance SupportStatus = "maintenance"
	// StatusDeprecated indicates a line scheduled for retirement; upgrades are recommended.
	StatusDeprecated SupportStatus = "deprecated"
	// StatusEOL indicates an End-of-Life line that no longer receives updates or security fixes.
	StatusEOL SupportStatus = "eol"
)

// MinGoVersion is the minimum supported Go toolchain version for Krewire.
const MinGoVersion = "1.22.0"

// ReleasePolicy defines the support, deprecation, and End-of-Life schedule for a release line.
type ReleasePolicy struct {
	Line              string        `json:"line"`
	Status            SupportStatus `json:"status"`
	ReleasedAt        string        `json:"released_at,omitempty"`
	DeprecatedAt      string        `json:"deprecated_at,omitempty"`
	EOLDate           string        `json:"eol_date,omitempty"`
	Replacement       string        `json:"replacement,omitempty"`
	Reason            string        `json:"reason,omitempty"`
	SecurityFixesOnly bool          `json:"security_fixes_only,omitempty"`
}

// LifecycleReport summarizes the computed support status of a version at a given point in time.
type LifecycleReport struct {
	Version      string        `json:"version"`
	Line         string        `json:"line"`
	Status       SupportStatus `json:"status"`
	Deprecated   bool          `json:"deprecated"`
	EOL          bool          `json:"eol"`
	DaysUntilEOL int           `json:"days_until_eol,omitempty"`
	EOLDate      string        `json:"eol_date,omitempty"`
	Replacement  string        `json:"replacement,omitempty"`
	Reason       string        `json:"reason,omitempty"`
}

// DeprecationNotice describes a deprecated API, directive, or behavior and its migration path.
type DeprecationNotice struct {
	ID          string `json:"id"`
	Symbol      string `json:"symbol"`
	Package     string `json:"package"`
	Since       string `json:"since"`
	RemovedIn   string `json:"removed_in,omitempty"`
	Replacement string `json:"replacement"`
	Note        string `json:"note,omitempty"`
}

// EcosystemLifecycle holds the canonical support and EOL schedule for Krewire release lines.
var EcosystemLifecycle = []ReleasePolicy{
	{
		Line:        "0.4",
		Status:      StatusActive,
		ReleasedAt:  "2026-04-01",
		Replacement: "0.4.x",
		Reason:      "Current active release line",
	},
	{
		Line:              "0.3",
		Status:            StatusMaintenance,
		ReleasedAt:        "2025-11-01",
		DeprecatedAt:      "2026-09-01",
		EOLDate:           "2027-03-01",
		Replacement:       "0.4.x",
		Reason:            "Maintenance mode; upgrade to 0.4.x for new features",
		SecurityFixesOnly: true,
	},
	{
		Line:         "0.2",
		Status:       StatusDeprecated,
		ReleasedAt:   "2025-06-01",
		DeprecatedAt: "2026-04-01",
		EOLDate:      "2026-12-31",
		Replacement:  "0.4.x",
		Reason:       "Deprecated release line approaching End-of-Life",
	},
	{
		Line:         "0.1",
		Status:       StatusEOL,
		ReleasedAt:   "2025-01-01",
		DeprecatedAt: "2025-09-01",
		EOLDate:      "2026-03-01",
		Replacement:  "0.4.x",
		Reason:       "End-of-Life reached; no further bug or security fixes",
	},
}

// EcosystemDeprecations lists active API and syntax deprecations across Krewire.
var EcosystemDeprecations = []DeprecationNotice{
	{
		ID:          "KIW-001",
		Symbol:      "{{if}} / {{else}} / {{range}} / {{end}}",
		Package:     "pkg.krewire.com/go/ui/kiw",
		Since:       "0.4.3",
		RemovedIn:   "0.5.0",
		Replacement: "<if={...}>, <else if={...}>, <else>, </if>, <for item in={...}>",
		Note:        "Legacy Go-template control blocks in .kiw files; run `krew lint --strict` to locate.",
	},
	{
		ID:          "KIW-002",
		Symbol:      "{#if} / {:else} / {/if} / {#each} / {/each}",
		Package:     "pkg.krewire.com/go/ui/kiw",
		Since:       "0.4.3",
		RemovedIn:   "0.5.0",
		Replacement: "<if={...}>, <else if={...}>, <else>, </if>, <for item in={...}>",
		Note:        "Legacy brace control blocks in .kiw files; run `krew lint --strict` to locate.",
	},
	{
		ID:          "APP-001",
		Symbol:      "app.ProviderFunc",
		Package:     "pkg.krewire.com/go/app",
		Since:       "0.4.4",
		RemovedIn:   "0.5.0",
		Replacement: "app.AppProvider (with Register, Boot, and Routes)",
		Note:        "Register-only provider adapter; migrate to AppProvider for two-phase Register/Boot lifecycle.",
	},
	{
		ID:          "APP-002",
		Symbol:      "(*app.Application).Route(...)",
		Package:     "pkg.krewire.com/go/app",
		Since:       "0.4.4",
		RemovedIn:   "0.5.0",
		Replacement: "routes/{web,api,mcp}.go + (*app.Application).RegisterRoutes(...) or AppProvider.Routes",
		Note:        "Inline routing in main.go; extract into dedicated routes/*.go files.",
	},
}

// Line returns the MAJOR.MINOR release line string for v (e.g. "0.4").
func (v Version) Line() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// CompatibleRange returns the semver-compatible version range for v using Krewire's compatibility rules.
func (v Version) CompatibleRange() string {
	if v.Major == 0 {
		return fmt.Sprintf(">=%s <%d.%d.0", v.String(), 0, v.Minor+1)
	}
	return fmt.Sprintf(">=%s <%d.0.0", v.String(), v.Major+1)
}

// NextBreakingVersion returns the next version where breaking changes may be introduced.
func (v Version) NextBreakingVersion() Version {
	if v.Major == 0 {
		return Version{Major: 0, Minor: v.Minor + 1, Patch: 0}
	}
	return Version{Major: v.Major + 1, Minor: 0, Patch: 0}
}

// LookupLifecycle returns the ReleasePolicy matching v's MAJOR.MINOR line, if registered.
func LookupLifecycle(v Version) (ReleasePolicy, bool) {
	line := v.Line()
	for _, p := range EcosystemLifecycle {
		if p.Line == line {
			return p, true
		}
	}
	return ReleasePolicy{}, false
}

// EvaluateLifecycle computes the lifecycle status of v relative to now.
func EvaluateLifecycle(v Version, now time.Time) LifecycleReport {
	line := v.Line()
	report := LifecycleReport{
		Version: v.String(),
		Line:    line,
		Status:  StatusActive,
	}

	policy, ok := LookupLifecycle(v)
	if !ok {
		return report
	}

	report.Status = policy.Status
	report.EOLDate = policy.EOLDate
	report.Replacement = policy.Replacement
	report.Reason = policy.Reason

	if policy.EOLDate != "" {
		if eolTime, err := time.Parse("2006-01-02", policy.EOLDate); err == nil {
			days := int(eolTime.Sub(now.Truncate(24*time.Hour)).Hours() / 24)
			if !now.Before(eolTime) {
				report.Status = StatusEOL
				report.EOL = true
				report.Deprecated = true
				report.DaysUntilEOL = 0
			} else {
				report.DaysUntilEOL = days
			}
		}
	}

	if !report.EOL && policy.DeprecatedAt != "" {
		if depTime, err := time.Parse("2006-01-02", policy.DeprecatedAt); err == nil {
			if !now.Before(depTime) && report.Status != StatusEOL {
				report.Status = StatusDeprecated
				report.Deprecated = true
			}
		}
	}

	if report.Status == StatusDeprecated {
		report.Deprecated = true
	}
	if report.Status == StatusEOL {
		report.EOL = true
		report.Deprecated = true
	}
	return report
}

// AllDeprecations returns all registered ecosystem deprecation notices.
func AllDeprecations() []DeprecationNotice {
	out := make([]DeprecationNotice, len(EcosystemDeprecations))
	copy(out, EcosystemDeprecations)
	return out
}

// ParseGoVersion parses a Go runtime or go.mod version string (e.g. "go1.23.4" or "1.22")
// into a semantic Version.
func ParseGoVersion(s string) (Version, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "go")
	if idx := strings.IndexAny(s, " \t"); idx > 0 {
		s = s[:idx]
	}
	if strings.Count(s, ".") == 1 {
		s += ".0"
	}
	return ParseVersion(s)
}

// CheckGoToolchain verifies that goVer satisfies minVer (using >= comparison).
// When goVer is empty, runtime.Version() is used.
func CheckGoToolchain(goVer, minVer string) error {
	if strings.TrimSpace(goVer) == "" {
		goVer = runtime.Version()
	}
	if strings.TrimSpace(minVer) == "" {
		minVer = MinGoVersion
	}
	actual, err := ParseGoVersion(goVer)
	if err != nil {
		return err
	}
	required, err := ParseGoVersion(minVer)
	if err != nil {
		return err
	}
	if actual.Less(required) {
		return fmt.Errorf("go toolchain %s is below minimum required %s", actual, required)
	}
	return nil
}

// CompatIssue describes a structured compatibility, deprecation, or EOL finding.
type CompatIssue struct {
	Consumer    string        `json:"consumer"`
	Dependency  string        `json:"dependency,omitempty"`
	Required    string        `json:"required,omitempty"`
	Actual      string        `json:"actual,omitempty"`
	Severity    string        `json:"severity"` // "error" | "warning"
	Kind        string        `json:"kind"`     // "incompatible" | "missing" | "deprecated" | "eol"
	Status      SupportStatus `json:"status,omitempty"`
	Message     string        `json:"message"`
	UpgradeHint string        `json:"upgrade_hint,omitempty"`
}

// CheckCompatibilityReport evaluates compatibility, deprecation, and EOL across
// actual module versions and declared consumer requirements.
func CheckCompatibilityReport(actual map[string]Version, reqs map[string]map[string]Version, now time.Time) []CompatIssue {
	var issues []CompatIssue

	for consumer, deps := range reqs {
		for dep, required := range deps {
			act, ok := actual[dep]
			if !ok {
				issues = append(issues, CompatIssue{
					Consumer:    consumer,
					Dependency:  dep,
					Required:    required.String(),
					Severity:    "error",
					Kind:        "missing",
					Message:     fmt.Sprintf("%s requires %s@%s but %s is not in workspace", consumer, dep, required, dep),
					UpgradeHint: fmt.Sprintf("Add or align %s to %s", dep, required.CompatibleRange()),
				})
				continue
			}
			if !act.IsCompatible(required) {
				issues = append(issues, CompatIssue{
					Consumer:    consumer,
					Dependency:  dep,
					Required:    required.String(),
					Actual:      act.String(),
					Severity:    "error",
					Kind:        "incompatible",
					Message:     fmt.Sprintf("%s requires %s@%s, got %s", consumer, dep, required, act),
					UpgradeHint: fmt.Sprintf("Upgrade %s to %s", dep, required.CompatibleRange()),
				})
			}
		}
	}

	for mod, ver := range actual {
		switch mod {
		case "krew", "auth", "cloud", "dash", "course":
			// Product/CLI repositories follow their own independent release tracks.
			continue
		}
		rep := EvaluateLifecycle(ver, now)
		if rep.EOL {
			issues = append(issues, CompatIssue{
				Consumer:    mod,
				Actual:      ver.String(),
				Severity:    "error",
				Kind:        "eol",
				Status:      rep.Status,
				Message:     fmt.Sprintf("%s@%s has reached End-of-Life (EOL %s)", mod, ver, rep.EOLDate),
				UpgradeHint: fmt.Sprintf("Upgrade %s to %s", mod, rep.Replacement),
			})
		} else if rep.Deprecated {
			issues = append(issues, CompatIssue{
				Consumer:    mod,
				Actual:      ver.String(),
				Severity:    "warning",
				Kind:        "deprecated",
				Status:      rep.Status,
				Message:     fmt.Sprintf("%s@%s is deprecated (EOL %s, %d days remaining)", mod, ver, rep.EOLDate, rep.DaysUntilEOL),
				UpgradeHint: fmt.Sprintf("Upgrade %s to %s", mod, rep.Replacement),
			})
		}
	}

	return issues
}
