package ssg

import (
	"fmt"
	"html/template"
	"sort"
	"strings"

	"pkg.krewire.com/go/core/env"
	kiwdsl "pkg.krewire.com/go/ui/kiw"
)

func (s *Site) markUsed(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.used[name] = true
}

// collectedCSS concatenates the scoped styles of every component and layout
// referenced during the last build, in deterministic order.
func (s *Site) collectedCSS() string {
	var out strings.Builder
	names := make([]string, 0, len(s.used))
	for name := range s.used {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if c, ok := s.comps[name]; ok && strings.TrimSpace(c.Style) != "" {
			out.WriteString("/* " + name + " */\n")
			out.WriteString(scopeCSS(`[data-`+s.prefix+`component="`+name+`"]`, c.Style, true))
			out.WriteString("\n")
			continue
		}
		if l, ok := s.layouts[name]; ok && strings.TrimSpace(l.Style) != "" {
			out.WriteString("/* " + name + " */\n")
			out.WriteString(scopeCSS(`[data-`+s.prefix+`layout="`+name+`"]`, l.Style, false))
			out.WriteString("\n")
		}
	}
	return out.String()
}

// asset resolves a logical asset path to its fingerprinted URL from the
// build manifest, falling back to a plain /assets/ path (KWF-DR5YU).
// Leading "/" and "assets/" prefixes are normalized before manifest lookup.
// When ASSET_URL or ASSETS_URL is set, it prefixes the asset path; otherwise
// the resolved URL is prefixed with the site's base path.
func (s *Site) asset(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || hasUnsafeScheme(trimmed) {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return trimmed
	}
	norm := strings.TrimPrefix(strings.TrimPrefix(trimmed, "/"), "assets/")
	resolved := ""
	if u, ok := s.manifest[norm]; ok {
		resolved = u
	} else if u, ok := s.manifest[trimmed]; ok {
		resolved = u
	} else {
		resolved = assetURL(norm)
	}
	if base := env.AssetURL(); base != "" {
		rel := strings.TrimPrefix(strings.TrimPrefix(resolved, "/"), "assets/")
		return strings.TrimRight(base, "/") + "/" + rel
	}
	return s.prefixBaseURL(resolved)
}

// assetLinks generates <link rel="stylesheet"> and <script src> HTML tags for
// all CSS and JS assets in resolved plan order, so the helper and automatic
// injection can never disagree about cascade order.
//
// The version argument is appended as a cache-busting query string (?v=<ver>).
// Usage in a layout: {{assetLinks .AssetVersion}}
func (s *Site) assetLinks(version string) template.HTML {
	versionSuffix := VersionQuery(version)
	cssURLs, jsURLs := s.InjectedAssets()
	var sb strings.Builder
	for _, url := range cssURLs {
		sb.WriteString(`<link rel="stylesheet" href="` + url + versionSuffix + `">` + "\n  ")
	}
	for _, url := range jsURLs {
		sb.WriteString(`<script src="` + url + versionSuffix + `"></script>` + "\n  ")
	}
	return template.HTML(strings.TrimRight(sb.String(), "\n  "))
}

// templateBasePath exposes the site's URL base to templates so hand-written
// links resolve against one source of truth instead of hardcoding a
// sub-path per layout. Root sites get "/", mounted sites "/guide/".
func (s *Site) templateBasePath() string {
	if s == nil || s.BasePath == "" {
		return "/"
	}
	return s.BasePath
}

// templateBaseURL prefixes one root-absolute path with the site's base for
// use inside templates: {{baseURL "/assets/app.js"}},
// {{baseURL "/#section"}}. Anything else passes through untouched.
func (s *Site) templateBaseURL(path string) string {
	return s.prefixBaseURL(path)
}

// dict builds a map from alternating key-value pairs for template calls like
// {{component "Card" (dict "Title" "Go" "Desc" "...")}} — frontmatter-free.
func dict(values ...any) (map[string]any, error) {
	if len(values)%2 != 0 {
		return nil, fmt.Errorf("dict: odd number of arguments")
	}
	m := make(map[string]any, len(values))
	for i := 0; i < len(values); i += 2 {
		k, ok := values[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key must be string, got %T", values[i])
		}
		var val any = values[i+1]
		if k == "Body" {
			if s, ok := values[i+1].(string); ok {
				val = template.HTML(s)
			}
		}
		setProp(m, k, val)
	}
	return m, nil
}

// setProp stores a component prop under its name and every alias of the
// lenient casing convention (kiw.PropAliases): variant/Variant,
// aria-label/ariaLabel/AriaLabel, id/ID. An alias never overwrites a prop
// that was passed explicitly.
func setProp(m map[string]any, k string, val any) {
	m[k] = val
	for _, alias := range kiwdsl.PropAliases(k)[1:] {
		if _, exists := m[alias]; !exists {
			m[alias] = val
		}
	}
}

// prepare parses component and layout templates into one template set.
