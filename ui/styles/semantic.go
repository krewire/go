package styles

import (
	"embed"
	"strings"
)

//go:embed src/semantic
var semanticFS embed.FS

func mustReadSemantic(trigger string) string {
	b, err := semanticFS.ReadFile("src/semantic/" + trigger + ".css")
	if err != nil {
		panic("styles: missing embedded semantic css " + trigger + ": " + err.Error())
	}
	return string(b)
}

// SemanticComponent holds pre-designed semantic component definitions.
type SemanticComponent struct {
	Name    string
	Trigger string // class trigger, e.g. "btn"
	CSS     string
}

// SemanticComponents lists all semantic components in KrewireCSS.
var SemanticComponents = []SemanticComponent{
	{Name: "Badge", Trigger: "badge", CSS: mustReadSemantic("badge")},
	{Name: "Card", Trigger: "card", CSS: mustReadSemantic("card")},
	{Name: "Button", Trigger: "btn", CSS: mustReadSemantic("btn")},
	{Name: "Alert", Trigger: "alert", CSS: mustReadSemantic("alert")},
	{Name: "Table", Trigger: "table", CSS: mustReadSemantic("table")},
	{Name: "Form", Trigger: "form", CSS: mustReadSemantic("form")},
	{Name: "AppShell", Trigger: "top-bar", CSS: mustReadSemantic("top-bar")},
	{Name: "Navbar", Trigger: "navbar", CSS: mustReadSemantic("navbar")},
	{Name: "Drawer", Trigger: "drawer", CSS: mustReadSemantic("drawer")},
	{Name: "Brand", Trigger: "brand", CSS: mustReadSemantic("brand")},
	{Name: "CodeInline", Trigger: "code-inline", CSS: mustReadSemantic("code-inline")},
	{Name: "ThemeSwitch", Trigger: "theme-switch", CSS: mustReadSemantic("theme-switch")},
	{Name: "AppLayout", Trigger: "app-shell", CSS: mustReadSemantic("app-shell")},
}

var semanticAliases = map[string][]string{
	"form":      {"form-group", "form-label", "form-input", "form-select", "form-textarea", "field-input"},
	"top-bar":   {"brand-icon-box", "brand-badge", "metric-card"},
	"app-shell": {"app-main", "app-sidebar", "sidebar-link", "nav-link"},
}

// RenderSemanticCSS generates the CSS rules for semantic components whose triggers are matched.
func RenderSemanticCSS(usedTriggers map[string]bool) string {
	var b strings.Builder
	for _, comp := range SemanticComponents {
		matched := usedTriggers[comp.Trigger] || usedTriggers[strings.ToLower(comp.Name)]
		if !matched {
			for _, alias := range semanticAliases[comp.Trigger] {
				if usedTriggers[alias] {
					matched = true
					break
				}
			}
		}
		if matched {
			b.WriteString(comp.CSS)
			b.WriteString("\n\n")
		}
	}
	return b.String()
}
