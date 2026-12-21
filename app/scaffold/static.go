// Package-level file for the static site (VariantStatic):
// krew init --site (or krew new <project> --site) writes a file-based site layout
// with views/{pages,layouts,components}/, public/, and a clean krewire.yaml.
package scaffold

import (
	"fmt"
)

// equipStatic shapes the bootstrap project into a modern file-based static site. The
// bootstrap's
// placeholder main.go is removed, and standard directories are populated.
func equipStatic(opts EquipOptions) ([]string, error) {
	if opts.Name == "" {
		return nil, fmt.Errorf("equip static: project name is required")
	}
	title := opts.Title
	if title == "" {
		title = opts.Name
	}
	files := []file{
		{"views/pages/index.kiw", staticIndexKiwTemplate(title)},
		{"views/layouts/Base.kiw", staticBaseLayoutTemplate()},
		{"views/components/Hero.kiw", staticHeroComponentTemplate()},
		{"public/favicon.svg", staticFaviconTemplate()},
		{"README.md", staticReadmeTemplate(opts.Name)},
	}
	report, err := writeVariant(opts.Dir, files)
	if err != nil {
		return nil, err
	}
	if err := removeBootstrapMain(opts.Dir); err != nil {
		return nil, err
	}
	return report, nil
}

func staticKrewireYamlTemplate(name string) string {
	return fmt.Sprintf(`project:
  name: %s
  version: 0.1.0

build:
  output: .krewire/build
  base: /

dev:
  port: 8080
`, name)
}

func staticIndexKiwTemplate(title string) string {
	return fmt.Sprintf(`---
title: %s
layout: Base
---

<section class="kui-hero kui-text-center kui-max-w-3xl kui-mx-auto">
  <h1 class="kui-text-4xl kui-font-black kui-tracking-tight kui-text-primary kui-mb-3">Welcome to {{.Title}}</h1>
  <p class="kui-text-lg kui-text-muted kui-mb-6">A fast, modern site built with Go and Krewire UI.</p>
  <Hero />
</section>
`, title)
}

func staticBaseLayoutTemplate() string {
	return `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}}</title>
  <link rel="icon" href="/favicon.svg" type="image/svg+xml">
  <link rel="stylesheet" href="/assets/krewire.css">
  <script src="/assets/krewire.js" defer></script>
</head>
<body class="kui-bg-bg kui-text-fg">
  <main class="kui-container kui-py-8">
    {{.Content}}
  </main>
</body>
</html>
`
}

func staticHeroComponentTemplate() string {
	return `<div class="kui-card kui-p-6 kui-text-left">
  <h3 class="kui-card-title">Getting Started</h3>
  <p class="kui-text-sm kui-text-muted kui-m-0">Edit <code class="kui-code-inline">views/pages/index.kiw</code> to customize this page, or run <code class="kui-code-inline">krew dev</code> to preview changes with instant rebuild.</p>
</div>
`
}

func staticFaviconTemplate() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">
  <rect width="32" height="32" rx="6" fill="#39D353"/>
  <path d="M16 6L26 24H6L16 6Z" fill="#0d1117"/>
</svg>
`
}

func staticReadmeTemplate(name string) string {
	return fmt.Sprintf(`# %s

A modern static website built with [Krewire](https://krewire.com).

## Development

Start the development server with file watching and auto-rebuild:

`+"```bash"+`
krew dev
`+"```"+`

Visit [http://localhost:8080](http://localhost:8080) to preview your site.

## Building for Production

Compile your site into static assets (`+"`.krewire/build`"+`):

`+"```bash"+`
krew build
`+"```"+`

Preview the production build:

`+"```bash"+`
krew serve
`+"```"+`
`, name)
}
