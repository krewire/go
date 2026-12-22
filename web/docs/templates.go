package book

import (
	"embed"
	"html/template"
	"path/filepath"

	"pkg.krewire.com/go/ui/styles"
	"pkg.krewire.com/go/ui/ts"
)

// content embeds the book HTML page templates. Stylesheets and runtime
// scripts come directly from the unified Krewire UI Design System
// (pkg.krewire.com/go/ui/styles and pkg.krewire.com/go/ui/ts) with zero fragmentation.
//
//go:embed templates
var content embed.FS

// parseTemplates loads the page templates from the embedded filesystem.
func parseTemplates() (*template.Template, error) {
	return template.ParseFS(content, "templates/*.tmpl")
}

// parseTemplatesWithOverrides loads embedded book templates first and then
// overlays any *.tmpl files found in each override directory, letting users
// override individual partials (such as navbar, sidebar, or footer) without
// replacing the entire book layout.
func parseTemplatesWithOverrides(overrideDirs ...string) (*template.Template, error) {
	tmpl, err := parseTemplates()
	if err != nil {
		return nil, err
	}
	for _, dir := range overrideDirs {
		if dir == "" {
			continue
		}
		matches, err := filepath.Glob(filepath.Join(dir, "*.tmpl"))
		if err != nil || len(matches) == 0 {
			continue
		}
		if _, err := tmpl.ParseFiles(matches...); err != nil {
			return nil, err
		}
	}
	return tmpl, nil
}

// BookCSS returns the unified Krewire UI stylesheet (tokens, components,
// and futuristic HUD reader layout).
func BookCSS() string {
	return styles.CSS
}

// Assets returns the unified Krewire UI design system assets (CSS and TS runtime).
func Assets() map[string]string {
	return map[string]string{
		StylesheetName: styles.CSS,
		ScriptName:     ts.Runtime(),
	}
}
