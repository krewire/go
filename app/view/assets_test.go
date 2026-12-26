package view

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/web/router"
)

func TestMountAssetsAndServeLanding(t *testing.T) {
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>Hello</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "krewire.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := router.New()
	MountAssets(r, dir)
	r.Get("/", ServeLanding(dir))
	r.Head("/", ServeLanding(dir))

	// GET /
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello") {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "style-src 'self' 'unsafe-inline'") {
		t.Fatalf("unexpected CSP: %q", csp)
	}

	// HEAD /
	recHead := httptest.NewRecorder()
	r.ServeHTTP(recHead, httptest.NewRequest(http.MethodHead, "/", nil))
	if recHead.Code != http.StatusOK {
		t.Fatalf("HEAD / = %d, want 200", recHead.Code)
	}

	// GET /assets/krewire.css
	recCSS := httptest.NewRecorder()
	r.ServeHTTP(recCSS, httptest.NewRequest(http.MethodGet, "/assets/krewire.css", nil))
	if recCSS.Code != http.StatusOK || !strings.Contains(recCSS.Body.String(), "body{}") {
		t.Fatalf("GET /assets/krewire.css = %d %q", recCSS.Code, recCSS.Body.String())
	}

	// Pre-set Cache-Control and Vary headers must be preserved by ServeLanding.
	r2 := router.New()
	r2.Get("/", func(w http.ResponseWriter, req *http.Request, p router.Params) {
		w.Header().Add("Vary", "Cookie")
		w.Header().Set("Cache-Control", "no-store")
		ServeLanding(dir)(w, req, p)
	})
	recCustom := httptest.NewRecorder()
	r2.ServeHTTP(recCustom, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := recCustom.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := recCustom.Header().Get("Vary"); got != "Cookie" {
		t.Fatalf("Vary = %q, want Cookie", got)
	}
}
