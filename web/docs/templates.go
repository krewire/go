package book

import (
	"embed"
	"html/template"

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
