package scaffold

import "strings"

func webLayoutsShellTemplate() string {
	return "// Package layouts defines the application page shells (FRK-STR-006).\n" +
		"package layouts\n\n" +
		"import \"pkg.krewire.com/go/web/server/ssg\"\n\n" +
		"const shellBody = \"<!DOCTYPE html>\\n\" +\n" +
		"\"<html lang=\\\"en\\\">\\n\" +\n" +
		"\"<head>\\n\" +\n" +
		"\"<meta charset=\\\"utf-8\\\">\\n\" +\n" +
		"\"<meta name=\\\"viewport\\\" content=\\\"width=device-width, initial-scale=1\\\">\\n\" +\n" +
		"\"<meta name=\\\"color-scheme\\\" content=\\\"light dark\\\">\\n\" +\n" +
		"\"<title>{{.Title}}</title>\\n\" +\n" +
		"\"<link rel=\\\"stylesheet\\\" href=\\\"/assets/krewire.css\\\">\\n\" +\n" +
		"\"<script src=\\\"/assets/krewire.js\\\" defer></script>\\n\" +\n" +
		"\"{{themeHead}}\\n\" +\n" +
		"\"</head>\\n\" +\n" +
		"\"<body class=\\\"kui-bg-bg kui-text-fg\\\">\\n\" +\n" +
		"\"<header class=\\\"kui-navbar\\\"><div class=\\\"kui-container kui-flex kui-items-center kui-justify-between kui-py-3\\\"><strong>Krewire App</strong>{{themeButton}}</div></header>\\n\" +\n" +
		"\"<main class=\\\"kui-container kui-py-8\\\">{{.Content}}</main>\\n\" +\n" +
		"\"<footer class=\\\"kui-footer\\\"><div class=\\\"kui-footer-inner\\\">Built with Krewire.</div></footer>\\n\" +\n" +
		"\"</body>\\n\" +\n" +
		"\"</html>\"\n\n" +
		"// Shell is the default application layout consuming the unified Krewire UI\n" +
		"// design system (/assets/krewire.css and /assets/krewire.js).\n" +
		"func Shell() ssg.Layout {\n" +
		"\treturn ssg.Layout{\n" +
		"\t\tName: \"Shell\",\n" +
		"\t\tBody: shellBody,\n" +
		"\t}\n" +
		"}\n"
}

func webPagesTemplate() string {
	return `// Package pages defines the application's SSR page definitions
// (FRK-STR-006): data + mounts registered at assembly time.
package pages

import (
	"net/http"
	"time"

	"pkg.krewire.com/go/web/server"
)

// Register wires all application pages into the web app.
func Register(a *web.App) {
	a.Page(web.PageSpec{
		Path:   "/",
		Title:  "Krewire Monolith",
		Layout: "Shell",
		Root:   "Hero",
		Data: map[string]any{
			"badge":    "v0.1.0",
			"title":    "One model, every mode",
			"subtitle": "SSR, API, and static export from a single runtime.",
			"cta_left": map[string]any{"label": "Read the docs", "href": "/docs"},
		},
		EmitProps: true,
		Scripts:   []string{"/static/app.js"},
	})

	a.Page(web.PageSpec{
		Path:   "/greet",
		Title:  "Greet",
		Layout: "Shell",
		Root:   "Hero",
		DataFunc: func(r *http.Request) (any, error) {
			name := r.URL.Query().Get("name")
			if name == "" {
				name = "world"
			}
			return map[string]any{
				"badge":    time.Now().Format("15:04:05"),
				"title":    "Hello, " + name,
				"subtitle": "This page is rendered per request.",
			}, nil
		},
	})
}
`
}

func webThemeTemplate() string {
	return `// Package theme defines the application palette and toggle styling
// (FRK-STR-006). Palette default: orange neon light/dark, as the ecosystem
// default.
package theme

import "pkg.krewire.com/go/ui/core"

// New returns the application theme with the canonical Krewire palette.
func New() *ui.Theme {
	return &ui.Theme{
		Light: ui.DefaultLightPalette,
		Dark:  ui.DefaultDarkPalette,
	}
}
`
}

func webComponentsTemplate() string {
	body := strings.ReplaceAll(`// Package components defines the application's SSR components (FRK-STR-006).
// Pages reference these by name via PageSpec.Root.
package components

import "pkg.krewire.com/go/web/server/ssg"

// heroBody is the default landing component. It expects a map with the keys
// badge, title, subtitle, and an optional cta_left map of label/href.
const heroBody = @@BT@@<section class="kui-hero kui-flex kui-flex-col kui-gap-4">
  {{if .badge}}<span class="kui-badge kui-badge-primary">{{.badge}}</span>{{end}}
  <h1 class="kui-text-4xl kui-font-black kui-tracking-tight kui-m-0">{{.title}}</h1>
  {{if .subtitle}}<p class="kui-text-base kui-text-muted kui-m-0">{{.subtitle}}</p>{{end}}
  {{if .cta_left}}<div><a class="kui-btn kui-btn-primary" href="{{.cta_left.href}}">{{.cta_left.label}}</a></div>{{end}}
</section>@@BT@@

// Hero returns the default page component using canonical Krewire UI classes.
func Hero() ssg.Component {
	return ssg.Component{
		Name: "Hero",
		Body: heroBody,
	}
}
`, "@@BT@@", "`")
	return body
}
