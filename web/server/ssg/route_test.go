package ssg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSiteRouteHelper(t *testing.T) {
	s := New().
		WithBasePath("/app").
		Page(Page{Path: "/", Title: "Home", Root: "home"}).
		Page(Page{Name: "docs.index", Path: "/docs", Title: "Docs", Root: "docs"}).
		NamedRoute("blog.post", "/blog/{slug}").
		NamedRoute("legacy.item", "/items/:id")

	cases := []struct {
		name   string
		params []any
		want   string
	}{
		{"home", nil, "/app/"},
		{"docs.index", nil, "/app/docs"},
		{"blog.post", []any{"slug", "hello world"}, "/app/blog/hello%20world"},
		{"legacy.item", []any{map[string]string{"id": "42"}}, "/app/items/42"},
		{"blog.post", nil, ""},
		{"unknown", nil, ""},
	}
	for _, tc := range cases {
		if got := s.Route(tc.name, tc.params...); got != tc.want {
			t.Errorf("Route(%q, %v) = %q, want %q", tc.name, tc.params, got, tc.want)
		}
	}
}

func TestLoadFromDir_RouteHelperInTemplate(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "views", "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "views", "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	layout := `<!doctype html><html><body><nav><a href={route('home')}>Home</a><a href={route('partners.dir')}>Partners</a></nav>{content}</body></html>`
	if err := os.WriteFile(filepath.Join(dir, "views", "layouts", "Base.kiw"), []byte(layout), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "views", "pages", "index.kiw"), []byte("---\nlayout: Base\n---\n<h1>Index</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "views", "pages", "agencies.kiw"), []byte("---\nname: partners.dir\nlayout: Base\n---\n<h1>Agencies</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	site, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	out := filepath.Join(dir, "out")
	if _, err := site.Build(out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	html, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(html)
	if !strings.Contains(got, `href="/"`) || !strings.Contains(got, `href="/agencies"`) {
		t.Fatalf("expected resolved route() links in output, got: %s", got)
	}
}

func TestSiteURLAndAssetHelpers(t *testing.T) {
	t.Setenv("DOCS_URL", "https://docs.example.test")
	t.Setenv("ASSETS_URL", "")
	t.Setenv("ASSET_URL", "")

	s := New().WithBasePath("/guide")
	s.manifest["app.js"] = "/assets/app.deadbeef.js"

	if got := s.URL("/about", "team"); got != "/guide/about/team" {
		t.Errorf("URL local = %q, want /guide/about/team", got)
	}
	if got := s.URL("https://example.org", "docs", "v1"); got != "https://example.org/docs/v1" {
		t.Errorf("URL external = %q, want https://example.org/docs/v1", got)
	}
	if got := s.URL("docs", "/getting-started"); got != "https://docs.example.test/getting-started" {
		t.Errorf("URL service = %q, want https://docs.example.test/getting-started", got)
	}
	if got := s.URL("#install"); got != "#install" {
		t.Errorf("URL anchor = %q, want #install", got)
	}
	if got := s.URL("javascript:alert(1)"); got != "" {
		t.Errorf("URL unsafe scheme must return empty, got %q", got)
	}

	// asset() normalizes leading "/" and "assets/" prefixes for manifest lookup.
	for _, in := range []string{"app.js", "assets/app.js", "/assets/app.js"} {
		if got := s.asset(in); got != "/guide/assets/app.deadbeef.js" {
			t.Errorf("asset(%q) = %q, want /guide/assets/app.deadbeef.js", in, got)
		}
	}
	if got := s.asset("javascript:alert(1)"); got != "" {
		t.Errorf("asset unsafe scheme must return empty, got %q", got)
	}

	t.Setenv("ASSET_URL", "https://cdn.example.test/assets")
	if got := s.asset("/assets/app.js"); got != "https://cdn.example.test/assets/app.deadbeef.js" {
		t.Errorf("asset with ASSET_URL = %q, want https://cdn.example.test/assets/app.deadbeef.js", got)
	}

	// route() preserves query and fragment suffixes.
	s.NamedRoute("docs.sec", "/docs/{slug}?tab=api#top")
	if got := s.Route("docs.sec", "slug", "intro"); got != "/guide/docs/intro?tab=api#top" {
		t.Errorf("Route with query/fragment = %q, want /guide/docs/intro?tab=api#top", got)
	}
}
