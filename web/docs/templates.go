package book

import (
	"embed"
	"html/template"
)

// content embeds the site templates and shipped assets.
//
//go:embed templates assets
var content embed.FS

// parseTemplates loads the page templates from the embedded filesystem.
func parseTemplates() (*template.Template, error) {
	return template.ParseFS(content, "templates/*.tmpl")
}

// BookCSS returns the documentation reader layout and component stylesheet
// (.topbar, .layout, .sidebar, .chapter, .overview-grid, theme toggle).
func BookCSS() string {
	b, err := content.ReadFile("assets/book.css")
	if err != nil {
		return ThemeModeVarsCSS + "\n" + ThemeToggleCSS
	}
	return string(b) + "\n" + ThemeModeVarsCSS + "\n" + ThemeToggleCSS
}

// Assets returns the site's shipped assets: name to file body. The theme-mode
// variables and toggle button styles are appended to the reader stylesheet so
// consumers never hardcode them.
func Assets() map[string]string {
	body, err := content.ReadFile("assets/krewire.css")
	if err != nil {
		return map[string]string{"assets/krewire.css": "/* krewire default stylesheet */\n" + BookCSS()}
	}
	css := string(body) + "\n" + BookCSS()
	return map[string]string{"assets/krewire.css": css}
}
