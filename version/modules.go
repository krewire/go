package version

import (
	"maps"
	"sort"
	"strings"
)

// ModuleVersions holds the canonical semantic version for each independent Go
// module in the krewire multi-module monorepo. Keys are module directory paths
// relative to the repository root (matching go.work entries without "./").
//
// Each module is versioned and released independently using Go's submodule tag
// convention: <module>/vMAJOR.MINOR.PATCH[-PRERELEASE] (for example,
// "orm/v0.2.0" or "cmd/go-krewire/v0.2.0").
var ModuleVersions = map[string]Version{
	"apicontract":    MustParseVersion("0.2.0"),
	"app":            MustParseVersion("0.2.0"),
	"assets":         MustParseVersion("0.2.0"),
	"auth":           MustParseVersion("0.2.0"),
	"book":           MustParseVersion("0.2.0"),
	"broadcast":      MustParseVersion("0.2.0"),
	"cache":          MustParseVersion("0.2.0"),
	"cloud":          MustParseVersion("0.2.0"),
	"cmd/go-krewire": MustParseVersion("0.2.0"),
	"collab":         MustParseVersion("0.2.0"),
	"commerce":       MustParseVersion("0.2.0"),
	"config":         MustParseVersion("0.2.0"),
	"conformance":    MustParseVersion("0.2.0"),
	"crypt":          MustParseVersion("0.2.0"),
	"env":            MustParseVersion("0.2.0"),
	"errs":           MustParseVersion("0.2.0"),
	"event":          MustParseVersion("0.2.0"),
	"feature":        MustParseVersion("0.2.0"),
	"file":           MustParseVersion("0.2.0"),
	"fs":             MustParseVersion("0.2.0"),
	"functional":     MustParseVersion("0.2.0"),
	"httpclient":     MustParseVersion("0.2.0"),
	"i18n":           MustParseVersion("0.2.0"),
	"inertia":        MustParseVersion("0.2.0"),
	"lifecycle":      MustParseVersion("0.2.0"),
	"log":            MustParseVersion("0.2.0"),
	"mail":           MustParseVersion("0.2.0"),
	"markdown":       MustParseVersion("0.2.0"),
	"model":          MustParseVersion("0.2.0"),
	"notification":   MustParseVersion("0.2.0"),
	"observe":        MustParseVersion("0.2.0"),
	"orm":            MustParseVersion("0.2.0"),
	"process":        MustParseVersion("0.2.0"),
	"queue":          MustParseVersion("0.2.0"),
	"resilience":     MustParseVersion("0.2.0"),
	"router":         MustParseVersion("0.2.0"),
	"runtime":        MustParseVersion("0.2.0"),
	"schedule":       MustParseVersion("0.2.0"),
	"search":         MustParseVersion("0.2.0"),
	"sec":            MustParseVersion("0.2.0"),
	"sms":            MustParseVersion("0.2.0"),
	"storage":        MustParseVersion("0.2.0"),
	"task":           MustParseVersion("0.2.0"),
	"testing":        MustParseVersion("0.2.0"),
	"toolchain":      MustParseVersion("0.2.0"),
	"validation":     MustParseVersion("0.2.0"),
	"vanity":         MustParseVersion("0.2.0"),
	"version":        CurrentVersion,
	"web":            MustParseVersion("0.2.0"),
	"workflow":       MustParseVersion("0.2.0"),
	"workgraph":      MustParseVersion("0.2.0"),
}

// ModuleVersion returns the registered version for the named module.
// Leading "./" is normalized before lookup.
func ModuleVersion(module string) (Version, bool) {
	norm := strings.TrimPrefix(strings.TrimSpace(module), "./")
	v, ok := ModuleVersions[norm]
	return v, ok
}

// AllModuleVersions returns a defensive copy of ModuleVersions.
func AllModuleVersions() map[string]Version {
	return maps.Clone(ModuleVersions)
}

// RegisteredModules returns a sorted list of all registered module names.
func RegisteredModules() []string {
	mods := make([]string, 0, len(ModuleVersions))
	for k := range ModuleVersions {
		mods = append(mods, k)
	}
	sort.Strings(mods)
	return mods
}

// ModuleTag formats the Go-standard submodule Git tag for module at version v,
// e.g. "orm/v0.2.0" or "cmd/go-krewire/v0.2.0".
func ModuleTag(module string, v Version) string {
	norm := strings.Trim(strings.TrimPrefix(strings.TrimSpace(module), "./"), "/")
	if norm == "" {
		return "v" + v.String()
	}
	return norm + "/v" + v.String()
}

// ParseModuleTag parses a Go submodule Git tag ("<module>/vMAJOR.MINOR.PATCH[-PRERELEASE]")
// into its module path and semantic Version.
func ParseModuleTag(tag string) (string, Version, bool) {
	idx := strings.LastIndex(tag, "/v")
	if idx <= 0 {
		return "", Version{}, false
	}
	mod := strings.Trim(tag[:idx], "/")
	verStr := tag[idx+1:]
	if mod == "" || !strings.HasPrefix(verStr, "v") {
		return "", Version{}, false
	}
	v, err := ParseVersion(verStr)
	if err != nil {
		return "", Version{}, false
	}
	return mod, v, true
}
