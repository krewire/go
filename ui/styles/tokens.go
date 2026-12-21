package styles

import (
	"regexp"
	"strings"
)

// ThemeTokens holds the design token values for the design system.
//
// Values are never declared here. They are derived from the canonical
// stylesheet embedded in this package so the Go API, the rendered CSS, and
// every consumer share a single source of truth.
type ThemeTokens struct {
	// Colors
	Primary          string
	PrimaryHover     string
	PrimaryContent   string
	PrimarySubtle    string
	Secondary        string
	SecondaryHover   string
	SecondaryContent string
	SecondarySubtle  string
	Accent           string
	AccentHover      string
	AccentContent    string
	AccentSubtle     string
	Success          string
	Info             string
	Warning          string
	Error            string

	// Neutrals
	BG           string
	BG2          string
	BG3          string
	FG           string
	FGMuted      string
	FGSubtle     string
	Border       string
	BorderSubtle string
	BorderFocus  string
	Surface      string
	SurfaceMuted string
	SurfaceGlass string
	BorderGlass  string

	// Shadows
	ShadowSM string
	Shadow   string
	ShadowMD string
	ShadowLG string
	ShadowXL string

	// Radii
	RadiusXS string
	RadiusSM string
	Radius   string
	RadiusMD string
	RadiusLG string
	RadiusXL string
}

var (
	lightVars = cssVars(cssThemeBlock(baseCSS, ":root"))
	// LightTheme is the light palette derived from the canonical stylesheet.
	LightTheme = themeFromCSS(lightVars, nil)
	// DarkTheme is the dark palette derived from the canonical stylesheet.
	// Properties not overridden by the dark rule are inherited from :root.
	DarkTheme = themeFromCSS(cssVars(cssThemeBlock(baseCSS, `[data-theme="dark"]`)), lightVars)
)

// themeFromCSS maps canonical custom property names onto ThemeTokens.
// Only names are declared here; every value comes from the stylesheet.
func themeFromCSS(v, inherited map[string]string) ThemeTokens {
	merged := make(map[string]string, len(v)+len(inherited))
	for name, value := range inherited {
		merged[name] = value
	}
	for name, value := range v {
		merged[name] = value
	}
	v = merged
	return ThemeTokens{
		Primary:          v["primary"],
		PrimaryHover:     v["primary-hover"],
		PrimaryContent:   v["primary-content"],
		PrimarySubtle:    v["primary-subtle"],
		Secondary:        v["secondary"],
		SecondaryHover:   v["secondary-hover"],
		SecondaryContent: v["secondary-content"],
		SecondarySubtle:  v["secondary-subtle"],
		Accent:           v["accent"],
		AccentHover:      v["accent-hover"],
		AccentContent:    v["accent-content"],
		AccentSubtle:     v["accent-subtle"],
		Success:          v["success"],
		Info:             v["info"],
		Warning:          v["warning"],
		Error:            v["error"],

		BG:           v["bg"],
		BG2:          v["bg-2"],
		BG3:          v["bg-3"],
		FG:           v["fg"],
		FGMuted:      v["fg-muted"],
		FGSubtle:     v["fg-subtle"],
		Border:       v["border"],
		BorderSubtle: v["border-subtle"],
		BorderFocus:  v["border-focus"],
		Surface:      v["surface"],
		SurfaceMuted: v["surface-muted"],
		SurfaceGlass: v["surface-glass"],
		BorderGlass:  v["border-glass"],

		ShadowSM: v["shadow-sm"],
		Shadow:   v["shadow"],
		ShadowMD: v["shadow-md"],
		ShadowLG: v["shadow-lg"],
		ShadowXL: v["shadow-xl"],

		RadiusXS: v["ui-radius-xs"],
		RadiusSM: v["ui-radius-sm"],
		Radius:   v["ui-radius"],
		RadiusMD: v["ui-radius-md"],
		RadiusLG: v["ui-radius-lg"],
		RadiusXL: v["ui-radius-xl"],
	}
}

// cssThemeBlock returns the balanced body of the first rule whose selector
// list contains marker. This avoids duplicating theme declarations in Go.
func cssThemeBlock(css, marker string) string {
	idx := strings.Index(css, marker)
	if idx < 0 {
		return ""
	}
	open := strings.IndexByte(css[idx:], '{')
	if open < 0 {
		return ""
	}
	start := idx + open + 1
	depth := 1
	for i := start; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return css[start:i]
			}
		}
	}
	return css[start:]
}

var (
	cssCommentPattern = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssVarPattern     = regexp.MustCompile(`--([a-zA-Z0-9-]+)\s*:\s*([^;{}]+);`)
)

// cssVars parses custom property declarations from a CSS rule body.
func cssVars(block string) map[string]string {
	vars := make(map[string]string)
	block = cssCommentPattern.ReplaceAllString(block, "")
	for _, match := range cssVarPattern.FindAllStringSubmatch(block, -1) {
		vars[match[1]] = strings.TrimSpace(match[2])
	}
	return vars
}
