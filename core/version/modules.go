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
	"ai/agent":                MustParseVersion("0.2.0"),
	"ai/boost":                MustParseVersion("0.2.0"),
	"ai/conformance":          MustParseVersion("0.2.0"),
	"ai/core":                 MustParseVersion("0.2.0"),
	"ai/memory":               MustParseVersion("0.2.0"),
	"ai/persona":              MustParseVersion("0.2.0"),
	"ai/providers":            MustParseVersion("0.2.0"),
	"ai/sdlc":                 MustParseVersion("0.2.0"),
	"ai/tools":                MustParseVersion("0.2.0"),
	"api/commerce":            MustParseVersion("0.2.0"),
	"api/contract":            MustParseVersion("0.2.0"),
	"async/feature":           MustParseVersion("0.2.0"),
	"async/process":           MustParseVersion("0.2.0"),
	"async/queue":             MustParseVersion("0.2.0"),
	"async/resilience":        MustParseVersion("0.2.0"),
	"async/schedule":          MustParseVersion("0.2.0"),
	"async/task":              MustParseVersion("0.2.0"),
	"async/workflow":          MustParseVersion("0.2.0"),
	"cloud":                   MustParseVersion("0.2.0"),
	"cmd/krewire-go":          MustParseVersion("0.2.0"),
	"core/app":                MustParseVersion("0.2.0"),
	"core/config":             MustParseVersion("0.2.0"),
	"core/env":                MustParseVersion("0.2.0"),
	"core/errors":             MustParseVersion("0.2.0"),
	"core/functional":         MustParseVersion("0.2.0"),
	"core/lifecycle":          MustParseVersion("0.2.0"),
	"core/log":                MustParseVersion("0.2.0"),
	"core/model":              MustParseVersion("0.2.0"),
	"core/plugin":             MustParseVersion("0.2.0"),
	"core/resolver":           MustParseVersion("0.2.0"),
	"core/version":            CurrentVersion,
	"data/cache":              MustParseVersion("0.2.0"),
	"data/db":                 MustParseVersion("0.2.0"),
	"data/file":               MustParseVersion("0.2.0"),
	"data/fs":                 MustParseVersion("0.2.0"),
	"data/mysql":              MustParseVersion("0.2.0"),
	"data/orm":                MustParseVersion("0.2.0"),
	"data/postgres":           MustParseVersion("0.2.0"),
	"data/redis":              MustParseVersion("0.2.0"),
	"data/search":             MustParseVersion("0.2.0"),
	"data/sqlite":             MustParseVersion("0.2.0"),
	"data/storage":            MustParseVersion("0.2.0"),
	"devtools/conformance":    MustParseVersion("0.2.0"),
	"devtools/templates":      MustParseVersion("0.2.0"),
	"devtools/testing":        MustParseVersion("0.2.0"),
	"devtools/toolchain":      MustParseVersion("0.2.0"),
	"mcp/transport":           MustParseVersion("0.2.0"),
	"messaging/broadcast":     MustParseVersion("0.2.0"),
	"messaging/collab":        MustParseVersion("0.2.0"),
	"messaging/event":         MustParseVersion("0.2.0"),
	"messaging/mail":          MustParseVersion("0.2.0"),
	"messaging/notification":  MustParseVersion("0.2.0"),
	"messaging/sms":           MustParseVersion("0.2.0"),
	"observability/telemetry": MustParseVersion("0.2.0"),
	"runtime/wasm":            MustParseVersion("0.2.0"),
	"runtime/workgraph":       MustParseVersion("0.2.0"),
	"security/auth":           MustParseVersion("0.2.0"),
	"security/crypto":         MustParseVersion("0.2.0"),
	"security/http":           MustParseVersion("0.2.0"),
	"security/validation":     MustParseVersion("0.2.0"),
	"tui/core":                MustParseVersion("0.2.0"),
	"tui/term":                MustParseVersion("0.2.0"),
	"ui/components":           MustParseVersion("0.2.0"),
	"ui/core":                 MustParseVersion("0.2.0"),
	"ui/dsl":                  MustParseVersion("0.2.0"),
	"ui/editors":              MustParseVersion("0.2.0"),
	"ui/form":                 MustParseVersion("0.2.0"),
	"ui/ts":                   MustParseVersion("0.2.0"),
	"ui/kiw":                  MustParseVersion("0.2.0"),
	"ui/node":                 MustParseVersion("0.2.0"),
	"ui/panel":                MustParseVersion("0.2.0"),
	"ui/styles":               MustParseVersion("0.2.0"),
	"ui/widget":               MustParseVersion("0.2.0"),
	"web/assets":              MustParseVersion("0.2.0"),
	"web/docs":                MustParseVersion("0.2.0"),
	"web/http":                MustParseVersion("0.2.0"),
	"web/i18n":                MustParseVersion("0.2.0"),
	"web/inertia":             MustParseVersion("0.2.0"),
	"web/markdown":            MustParseVersion("0.2.0"),
	"web/router":              MustParseVersion("0.2.0"),
	"web/server":              MustParseVersion("0.2.0"),
	"web/svelte":              MustParseVersion("0.2.0"),
	"web/tailwind":            MustParseVersion("0.2.0"),
	"web/vanity":              MustParseVersion("0.2.0"),
	"web/vue":                 MustParseVersion("0.2.0"),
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
