package ts

import "embed"

//go:embed embedded/behaviors
var behaviorFS embed.FS

func mustReadBehavior(name string) string {
	b, err := behaviorFS.ReadFile("embedded/behaviors/" + name + ".ts")
	if err != nil {
		panic("ts: missing embedded behavior " + name + ": " + err.Error())
	}
	return string(b)
}

type behaviorSpec struct {
	name     string
	triggers []string
	body     string
}

var behaviorRegistry = []behaviorSpec{
	{name: "toggle", triggers: []string{"toggle", "target", "navbar", "hamburger"}, body: mustReadBehavior("toggle")},
	{name: "dismiss", triggers: []string{"dismiss", "alert"}, body: mustReadBehavior("dismiss")},
	{name: "copy", triggers: []string{"copy", "terminal", "code-window", "codeblock"}, body: mustReadBehavior("copy")},
	{name: "tabs", triggers: []string{"tab", "tabs", "tablist"}, body: mustReadBehavior("tabs")},
	{name: "modal", triggers: []string{"modal", "modal-open", "modal-close"}, body: mustReadBehavior("modal")},
	{name: "drawer", triggers: []string{"drawer", "drawer-toggle", "drawer-open", "drawer-close"}, body: mustReadBehavior("drawer")},
	{name: "dropdown", triggers: []string{"dropdown", "dropdown-toggle", "dropdown-menu"}, body: mustReadBehavior("dropdown")},
	{name: "toast", triggers: []string{"toast", "toaster"}, body: mustReadBehavior("toast")},
	{name: "command-palette", triggers: []string{"command-palette", "command-palette-trigger", "command-palette-open"}, body: mustReadBehavior("command-palette")},
	{name: "collapse", triggers: []string{"collapse", "accordion"}, body: mustReadBehavior("collapse")},
	{name: "theme", triggers: []string{"theme", "theme-toggle"}, body: mustReadBehavior("theme")},
	{name: "sidebar", triggers: []string{"sidebar", "sidebar-toggle", "menu-toggle"}, body: mustReadBehavior("sidebar")},
	{name: "lang", triggers: []string{"lang", "i18n", "lang-toggle"}, body: mustReadBehavior("lang")},
	{name: "transition", triggers: []string{"transition", "enter", "leave", "animate"}, body: mustReadBehavior("transition")},
	{name: "reveal", triggers: []string{"reveal", "onscroll", "scroll-reveal", "data-reveal"}, body: mustReadBehavior("reveal")},
	{name: "learning-progress", triggers: []string{"learning-progress", "lesson-complete", "chapter-card", "course-progress", "mark-done", "learning-guide", "lesson-progress"}, body: mustReadBehavior("learning-progress")},
	{name: "password-toggle", triggers: []string{"password", "password-toggle"}, body: mustReadBehavior("password-toggle")},
	{name: "code-input", triggers: []string{"code-input", "code-inputs", "code-slot", "otp"}, body: mustReadBehavior("code-input")},
	{name: "fx", triggers: []string{"fx", "card", "btn", "metric-card", "stat", "stat-card", "chapter-card", "learning-guide", "navbar", "topbar", "top-bar", "glow-card", "btn-cyber", "count", "preloader"}, body: mustReadBehavior("fx")},
	{name: "reader", triggers: []string{"reader", "sidebar", "toc", "docs", "book", "course", "chapter"}, body: mustReadBehavior("reader")},
}
