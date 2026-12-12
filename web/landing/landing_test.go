package landing

import (
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krewire/krewire/web/ssg"
)

var update = flag.Bool("update", false, "rewrite golden files and the published schema")

type memStore struct {
	pages     map[string]Page
	theme     Theme
	templates map[string][]Section
}

func (m *memStore) Page(_ context.Context, tenant, slug string) (Page, error) {
	p, ok := m.pages[tenant+"/"+slug]
	if !ok {
		return Page{}, ErrNotFound
	}
	return p, nil
}

func (m *memStore) Published(_ context.Context, tenant string) ([]string, error) {
	var out []string
	for k := range m.pages {
		if t, slug, _ := strings.Cut(k, "/"); t == tenant {
			out = append(out, slug)
		}
	}
	sortStrings(out)
	return out, nil
}

func (m *memStore) Theme(context.Context, string) (Theme, error) { return m.theme, nil }

func (m *memStore) Template(_ context.Context, _ string, id string) ([]Section, error) {
	return m.templates[id], nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func fixture(t *testing.T) Page {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "page.json"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// existingLinks resolves only the targets the test store knows about.
var existingLinks = LinkResolverFunc(func(ctx context.Context, tenant string, l Link) (string, bool) {
	known := map[string]bool{"page/about": true, "product/sourdough": true}
	if l.Kind != LinkHome && !known[l.Kind+"/"+l.Target] {
		return "", false
	}
	return PathLinks{}.ResolveLink(ctx, tenant, l)
})

func newTestRenderer(t *testing.T, store *memStore, preview bool) *Renderer {
	t.Helper()
	r, err := NewRenderer(Options{Links: existingLinks, Templates: store, Preview: preview})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func testStore(t *testing.T) *memStore {
	return &memStore{
		pages: map[string]Page{"acme/index": fixture(t)},
		theme: Theme{Width: "wide", Font: "serif"},
		templates: map[string][]Section{"footer": {
			{Type: "divider"},
			{Type: "text", Props: map[string]any{"text": "Saved footer block"}},
			{Type: "template", Props: map[string]any{"templateId": "footer"}},
		}},
	}
}

func render(t *testing.T, r *Renderer, req Request, p Page) string {
	t.Helper()
	out, err := r.Render(context.Background(), req, p)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func serve(t *testing.T, h http.Handler, path, ua, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("User-Agent", ua)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func handlerFor(r *Renderer, store *memStore) http.Handler {
	return r.Handler(HandlerOptions{
		Store:  store,
		Tenant: func(*http.Request) (string, error) { return "acme", nil },
		Viewer: func(req *http.Request) Viewer {
			c, err := req.Cookie("session")
			return Viewer{Member: err == nil && c.Value == "member"}
		},
	})
}

// TestSSREqualsSSG is the golden test: for the same page and tenant the SSR
// response and the file web/ssg builds are byte-identical, and both match
// testdata/index.golden.html.
func TestSSREqualsSSG(t *testing.T) {
	store := testStore(t)
	r := newTestRenderer(t, store, false)

	rec := serve(t, handlerFor(r, store), "/", "Mozilla/5.0", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("SSR status %d: %s", rec.Code, rec.Body.String())
	}

	site := ssg.New()
	files, err := r.Export(context.Background(), store, "acme", site)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "index.html" {
		t.Fatalf("exported %v", files)
	}
	dir := t.TempDir()
	if _, err := site.Build(dir); err != nil {
		t.Fatal(err)
	}
	static, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != string(static) {
		t.Fatal("SSR output differs from the SSG build")
	}

	golden := filepath.Join("testdata", "index.golden.html")
	if *update {
		if err := os.WriteFile(golden, static, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if string(want) != string(static) {
		t.Error("output differs from testdata/index.golden.html (run go test -update after reviewing)")
	}
	for _, s := range []string{`<main class="kiw-landing kiw-pw-wide kiw-font-serif" data-kiw-page="index">`, "Saved footer block"} {
		if !strings.Contains(string(static), s) {
			t.Errorf("output lacks %q", s)
		}
	}
	if strings.Count(string(static), "Saved footer block") != 1 {
		t.Error("a self-including template must render once")
	}
}

// TestSSRIgnoresUserAgent: device visibility is CSS, so every user agent gets
// the same bytes and hydration can never mismatch.
func TestSSRIgnoresUserAgent(t *testing.T) {
	store := testStore(t)
	h := handlerFor(newTestRenderer(t, store, false), store)
	first := serve(t, h, "/", "", "").Body.String()
	for _, ua := range []string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) Mobile Safari/537.36",
		"Googlebot/2.1",
	} {
		if got := serve(t, h, "/", ua, "").Body.String(); got != first {
			t.Errorf("output for %q differs from the output without a user agent", ua)
		}
	}
	for _, class := range []string{"kiw-vis-desktop", "kiw-vis-mobile"} {
		if !strings.Contains(first, class) {
			t.Errorf("device visibility class %s missing", class)
		}
	}
}

func TestLoginVisibilityIsServerSide(t *testing.T) {
	store := testStore(t)
	h := handlerFor(newTestRenderer(t, store, false), store)
	anon := serve(t, h, "/", "x", "")
	if strings.Contains(anon.Body.String(), "MEMBER-ONLY") || strings.Contains(anon.Body.String(), "Member price") {
		t.Error("anonymous response contains a member-only section")
	}
	if !strings.Contains(anon.Body.String(), "GUEST-SIGN-UP-PROMPT") {
		t.Error("anonymous response lacks the guest section")
	}
	if cc := anon.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("Cache-Control = %q for a login-dependent page", cc)
	}
	member := serve(t, h, "/", "x", "session=member").Body.String()
	if !strings.Contains(member, "MEMBER-ONLY-10-PERCENT") || strings.Contains(member, "GUEST-SIGN-UP-PROMPT") {
		t.Error("member response must show member sections and hide guest sections")
	}
}

func TestUnknownSectionType(t *testing.T) {
	store := testStore(t)
	page := fixture(t)
	prod := render(t, newTestRenderer(t, store, false), Request{Tenant: "acme"}, page)
	if strings.Contains(prod, "hologram") || strings.Contains(prod, "kiw-sec-unknown") {
		t.Error("production must render nothing for an unknown section type")
	}
	preview := render(t, newTestRenderer(t, store, true), Request{Tenant: "acme"}, page)
	if !strings.Contains(preview, `data-kiw-unknown-type="hologram"`) {
		t.Error("preview must render a placeholder for an unknown section type")
	}
	for _, out := range []string{prod, preview} {
		if strings.Contains(out, "RAW-PROPS") || strings.Contains(out, "secret") {
			t.Error("raw props of an unknown section were rendered")
		}
	}
	evil := Page{SchemaVersion: SchemaVersion, Title: "x", Sections: []Section{{Type: `<img src=x onerror=alert(1)>`}}}
	out := render(t, newTestRenderer(t, store, true), Request{}, evil)
	if strings.Contains(out, "<img src=x") {
		t.Error("unknown type name was not escaped in the placeholder")
	}
}

func TestLinks(t *testing.T) {
	out := render(t, newTestRenderer(t, testStore(t), false), Request{Tenant: "acme"}, fixture(t))
	for _, want := range []string{
		`href="/about"`,              // typed page link resolved
		`href="/products/sourdough"`, // typed product link resolved
		`href="#menu"`, `href="https://wa.me/620000"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if !strings.Contains(out, `<a class="kiw-snav-link" href="/">Gone</a>`) {
		t.Error("a link to a deleted page must fall back to the home page")
	}

	unsafe := LinkResolverFunc(func(context.Context, string, Link) (string, bool) { return "javascript:alert(1)", true })
	r, err := NewRenderer(Options{Links: unsafe})
	if err != nil {
		t.Fatal(err)
	}
	p := Page{SchemaVersion: SchemaVersion, Title: "x", Sections: []Section{{Type: "nav", Props: map[string]any{
		"items": []any{map[string]any{"label": "A", "link": map[string]any{"kind": "page", "target": "a"}}}}}}}
	if got := render(t, r, Request{}, p); strings.Contains(got, "javascript:") || !strings.Contains(got, `href="/"`) {
		t.Error("an unsafe URL from a resolver must fall back to the home page")
	}
}

func TestManualLinksRejectScriptURLs(t *testing.T) {
	for _, u := range []string{
		"javascript:alert(1)", "JavaScript:alert(1)", " javascript:alert(1)", "java\tscript:alert(1)",
		"java\nscript:x", "data:text/html,<script>alert(1)</script>", "DATA:image/svg+xml,x", "vbscript:x",
		"jav&#x09;ascript:x", "javascript :x", `\\evil.example`, "",
	} {
		if _, ok := SafeURL(u); ok && u != "jav&#x09;ascript:x" {
			t.Errorf("SafeURL(%q) accepted", u)
		}
		p := Page{SchemaVersion: SchemaVersion, Title: "x", Sections: []Section{{Type: "buttons", Props: map[string]any{
			"items": []any{map[string]any{"label": "Go", "link": map[string]any{"kind": "url", "url": u}}}}}}}
		_, errs := Validate(p)
		if u != "jav&#x09;ascript:x" && !hasRule(errs, "/sections/0/props/items/0/link/url", "unsafe_url") {
			t.Errorf("Validate(%q): no unsafe_url error in %v", u, errs)
		}
		out := render(t, mustRenderer(t), Request{}, p)
		if strings.Contains(strings.ToLower(out), `href="javascript`) || strings.Contains(strings.ToLower(out), `href="data:`) {
			t.Errorf("%q rendered as a link", u)
		}
	}
	for _, u := range []string{"/", "/about", "#faq", "?q=1", "https://example.com/a?b=c", "http://x.test", "mailto:a@b.c", "tel:+62123", "about-us"} {
		if _, ok := SafeURL(u); !ok {
			t.Errorf("SafeURL(%q) refused", u)
		}
	}
	for _, u := range []string{"/img/a.png", "https://cdn.test/a.png"} {
		if !SafeResourceURL(u) {
			t.Errorf("SafeResourceURL(%q) refused", u)
		}
	}
	for _, u := range []string{"data:image/png;base64,AAAA", "javascript:x", "mailto:a@b.c"} {
		if SafeResourceURL(u) {
			t.Errorf("SafeResourceURL(%q) accepted", u)
		}
	}
}

func mustRenderer(t *testing.T) *Renderer {
	t.Helper()
	r, err := NewRenderer(Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func hasRule(errs Errors, path, rule string) bool {
	for _, e := range errs {
		if e.Path == path && e.Rule == rule {
			return true
		}
	}
	return false
}

func TestRichTextIsSanitized(t *testing.T) {
	out := render(t, mustRenderer(t), Request{}, fixture(t))
	if !strings.Contains(out, "<p>Baked <strong>this morning</strong>.</p>") {
		t.Error("allowed rich text markup was lost")
	}
	if strings.Contains(out, "alert(1)") {
		t.Error("a script from rich text reached the output")
	}
}

func TestStructuredErrorsMarshal(t *testing.T) {
	_, errs := Validate(Page{SchemaVersion: SchemaVersion, Title: "x", Sections: []Section{{Type: "text", Props: map[string]any{"level": "9"}}}})
	b, err := json.Marshal(errs)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `[{"path":"/sections/0/props/level","rule":"enum","message":"must be one of 1, 2, 3, 4"}]` {
		t.Errorf("errors = %s", b)
	}
}
