package help_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/krewire/krewire/book/help"
)

const connectDOKU = `---
title: Connect DOKU payments
summary: Accept QRIS and virtual accounts.
tags: [payments, doku]
related: [custom-domain]
video:
  provider: youtube
  id: dQw4w9WgXcQ
  start: 30
---
# Connect DOKU

Paste your keys.

<iframe src="https://evil.example/embed"></iframe>
<script>alert(1)</script>
<img src=x onerror="alert(2)">
`

func content() fstest.MapFS {
	return fstest.MapFS{
		"10-payments/_index.md":          {Data: []byte("---\ntitle: Payments\ndescription: Accept payments\n---\n")},
		"10-payments/10-connect-doku.md": {Data: []byte(connectDOKU)},
		"10-payments/20-refunds.md":      {Data: []byte("---\ntags: [payments]\n---\n# Refunds\n\nHow refunds work.\n")},
		"20-domains/10-custom-domain.md": {Data: []byte("---\ntags: [domain]\nrelated: [custom-domain]\n---\n# Custom domain\n")},
		"20-domains/20-dns.md":           {Data: []byte("---\ntags: [domain, payments]\n---\n# DNS records\n")},
	}
}

func compile(t *testing.T, fsys fstest.MapFS, lang string) *help.Center {
	t.Helper()
	c, err := help.Compile(context.Background(), help.FSSource{FS: fsys}, help.Options{Lang: lang})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func page(t *testing.T, pages []help.Page, path string) string {
	t.Helper()
	for _, p := range pages {
		if p.Path == path {
			return string(p.Body)
		}
	}
	t.Fatalf("no page %s", path)
	return ""
}

func TestCompileStructure(t *testing.T) {
	c := compile(t, content(), "")
	if len(c.Categories) != 2 || c.Categories[0].Slug != "payments" || c.Categories[0].Title != "Payments" ||
		c.Categories[0].Description != "Accept payments" || c.Categories[1].Title != "domains" {
		t.Fatalf("categories: %+v %+v", c.Categories[0], c.Categories[1])
	}
	a, ok := c.Article("connect-doku")
	if !ok || a.Category != "payments" || a.Title != "Connect DOKU payments" || a.Order != 10 || len(a.Version) != 12 ||
		a.Video == nil || a.Video.Start != 30 || a.Lang != "en" {
		t.Fatalf("article: %+v", a)
	}
	if got := c.Categories[0].Articles; got[0].Slug != "connect-doku" || got[1].Slug != "refunds" {
		t.Fatal("articles must follow their order prefix")
	}
}

func TestRawIframeStrippedVideoEmbeddedOnce(t *testing.T) {
	c := compile(t, content(), "")
	pages, err := help.Pages(c, help.SiteOptions{Title: "Help"})
	if err != nil {
		t.Fatal(err)
	}
	html := page(t, pages, "payments/connect-doku.html")
	if strings.Count(html, "<iframe") != 1 ||
		!strings.Contains(html, `<iframe src="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?start=30"`) {
		t.Fatalf("want exactly one allow-listed embed:\n%s", html)
	}
	for _, bad := range []string{"evil.example", "alert(1)", "onerror"} {
		if strings.Contains(html, bad) {
			t.Errorf("raw markup survived: %s", bad)
		}
	}
	if !strings.Contains(html, `frame-src https://www.youtube-nocookie.com`) {
		t.Error("the CSP must restrict frames to the allow-list")
	}
	if strings.Contains(page(t, pages, "payments/refunds.html"), "<iframe") {
		t.Error("an article without video must have no iframe")
	}
}

func TestInvalidVideoFailsWithFileAndLine(t *testing.T) {
	cases := []struct {
		name, src, field string
		line             int
	}{
		{"bad id", "---\ntitle: X\nvideo:\n  provider: youtube\n  id: \"abc\\\"><script>\"\n---\n# X\n", "video.id", 5},
		{"short id", "\n---\nvideo:\n  provider: youtube\n  id: abc\n---\n", "video.id", 5},
		{"provider", "---\nvideo:\n  provider: vimeo\n  id: dQw4w9WgXcQ\n---\n", "video.provider", 3},
		{"start", "---\nvideo:\n  provider: youtube\n  id: dQw4w9WgXcQ\n  start: -1\n---\n", "video.start", 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := content()
			fsys["10-payments/30-bad.md"] = &fstest.MapFile{Data: []byte(tc.src)}
			_, err := help.Compile(context.Background(), help.FSSource{FS: fsys}, help.Options{})
			var be *help.BuildError
			if !errors.As(err, &be) || !errors.Is(err, help.ErrBuild) || be.File != "10-payments/30-bad.md" ||
				be.Line != tc.line || be.Field != tc.field {
				t.Fatalf("want %s at line %d, got %#v (%v)", tc.field, tc.line, be, err)
			}
			if !strings.HasPrefix(err.Error(), "10-payments/30-bad.md:") {
				t.Fatalf("error must start with file:line: %v", err)
			}
		})
	}
}

func TestRelatedArticles(t *testing.T) {
	c := compile(t, content(), "")
	slugs := func(slug string) []string {
		a, _ := c.Article(slug)
		var out []string
		for _, r := range a.RelatedArticles {
			out = append(out, r.Slug)
		}
		return out
	}
	// Explicit first, then shared tags (refunds and dns share "payments").
	if got := strings.Join(slugs("connect-doku"), ","); got != "custom-domain,refunds,dns" {
		t.Fatalf("connect-doku related: %s", got)
	}
	// custom-domain lists itself explicitly: it must never appear.
	if got := strings.Join(slugs("custom-domain"), ","); got != "dns" {
		t.Fatalf("custom-domain related: %s", got)
	}
	for _, a := range c.Articles() {
		for _, r := range a.RelatedArticles {
			if r == a {
				t.Fatalf("%s lists itself", a.Slug)
			}
		}
	}
	fsys := content()
	fsys["20-domains/30-x.md"] = &fstest.MapFile{Data: []byte("---\nrelated: [nope]\n---\n")}
	_, err := help.Compile(context.Background(), help.FSSource{FS: fsys}, help.Options{})
	var be *help.BuildError
	if !errors.As(err, &be) || be.Field != "related" || be.Line != 2 {
		t.Fatalf("unknown related slug: %v", err)
	}
	pages, _ := help.Pages(c, help.SiteOptions{})
	if html := page(t, pages, "payments/connect-doku.html"); !strings.Contains(html, `href="/domains/custom-domain"`) {
		t.Fatal("related links missing from the page")
	}
}

func TestStaticBuildWithoutDynamicFeatures(t *testing.T) {
	c := compile(t, content(), "")
	pages, err := help.Pages(c, help.SiteOptions{Base: "/help/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		if p.Path == "help.js" || strings.Contains(string(p.Body), "data-help-api") {
			t.Fatalf("static build must not ship dynamic widgets (%s)", p.Path)
		}
	}
	html := page(t, pages, "payments/connect-doku.html")
	if !strings.Contains(html, `href="/help/help.css"`) || !strings.Contains(html, "Paste your keys.") {
		t.Fatal("static article incomplete")
	}
	dir := t.TempDir()
	paths, err := help.Build(c, dir, help.SiteOptions{})
	if err != nil || len(paths) != len(pages) {
		t.Fatalf("build: %v %d", err, len(paths))
	}
	if _, err := os.Stat(filepath.Join(dir, "domains", "dns.html")); err != nil {
		t.Fatal(err)
	}
}

// TestDynamicWidgetsDegradeGracefully checks the progressive enhancement
// contract: widgets ship hidden, appear only after the API answers, and the
// script never injects server text as HTML.
func TestDynamicWidgetsDegradeGracefully(t *testing.T) {
	c := compile(t, content(), "")
	pages, err := help.Pages(c, help.SiteOptions{API: "/api/help"})
	if err != nil {
		t.Fatal(err)
	}
	html := page(t, pages, "payments/connect-doku.html")
	if !strings.Contains(html, `data-help-api="/api/help"`) || strings.Count(html, "data-help-dynamic hidden") != 3 ||
		!strings.Contains(html, `data-help-unavailable hidden`) {
		t.Fatalf("widgets must ship hidden:\n%s", html)
	}
	js := page(t, pages, "help.js")
	for _, want := range []string{`call("GET", "/status").then(`, "unavailable);", "textContent", "AbortController"} {
		if !strings.Contains(js, want) {
			t.Errorf("help.js lacks %q", want)
		}
	}
	if strings.Contains(js, "innerHTML") {
		t.Error("help.js must not insert HTML")
	}
}

func TestIndonesianLabels(t *testing.T) {
	c := compile(t, content(), "id")
	pages, _ := help.Pages(c, help.SiteOptions{API: "/api/help"})
	html := page(t, pages, "payments/refunds.html")
	if !strings.Contains(html, `<html lang="id">`) || !strings.Contains(html, "Apakah artikel ini membantu?") ||
		!strings.Contains(html, `"pending":"Terima kasih! Komentar Anda tampil setelah dimoderasi."`) {
		t.Fatalf("Indonesian labels missing:\n%s", html)
	}
}
