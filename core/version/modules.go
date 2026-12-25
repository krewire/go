package version

import (
	"maps"
	"sort"
	"strings"
)

// ModuleVersions holds the canonical semantic version for each Go module in
// go.work. Keys are module directory paths relative to the repository root.
//
// Each module is tagged using Go's submodule convention:
// <module>/vMAJOR.MINOR.PATCH[-PRERELEASE].
var ModuleVersions = map[string]Version{
	"ai":                CurrentVersion,
	"app":               CurrentVersion,
	"async":             CurrentVersion,
	"cache":             CurrentVersion,
	"config":            CurrentVersion,
	"core":              CurrentVersion,
	"data":              CurrentVersion,
	"infra":             CurrentVersion,
	"internal/devtools": CurrentVersion,
	"mcp":               CurrentVersion,
	"messaging":         CurrentVersion,
	"observability":     CurrentVersion,
	"runtime":           CurrentVersion,
	"security":          CurrentVersion,
	"testing":           CurrentVersion,
	"tui":               CurrentVersion,
	"ui":                CurrentVersion,
	"util":              CurrentVersion,
	"web":               CurrentVersion,
}

// ModuleVersion returns the registered Version for module, if present.
func ModuleVersion(module string) (Version, bool) {
	norm := strings.Trim(strings.TrimPrefix(strings.TrimSpace(module), "./"), "/")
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

// ModuleTag formats the Go submodule Git tag for module at version v.
func ModuleTag(module string, v Version) string {
	norm := strings.Trim(strings.TrimPrefix(strings.TrimSpace(module), "./"), "/")
	if norm == "" {
		return "v" + v.String()
	}
	return norm + "/v" + v.String()
}

// ParseModuleTag parses "<module>/vMAJOR.MINOR.PATCH[-PRERELEASE]" into its
// module path and semantic Version.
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
