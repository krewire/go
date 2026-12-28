package view

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	sec "pkg.krewire.com/go/security/http"
	"pkg.krewire.com/go/web/router"
)

// MountAssets serves prebuilt Krewire UI assets (krewire.css, krewire.js, and
// sibling files) from dir under the canonical /assets/ URL prefix.
// It prefers "<dir>/assets" when present, otherwise serves directly from dir.
func MountAssets(r *router.Router, dir string) {
	if r == nil || strings.TrimSpace(dir) == "" {
		return
	}
	assetsDir := dir
	if fi, err := os.Stat(filepath.Join(dir, "assets")); err == nil && fi.IsDir() {
		assetsDir = filepath.Join(dir, "assets")
	}
	r.Static("/assets", assetsDir)
}

// ServeLanding serves a prebuilt landing page HTML file (index.html inside dir)
// with the standard Krewire UI CSP header so built-in styles and interactions work.
func ServeLanding(dir string) router.HandlerFunc {
	indexPath := filepath.Join(dir, "index.html")
	return func(w http.ResponseWriter, req *http.Request, _ router.Params) {
		data, err := os.ReadFile(indexPath)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if w.Header().Get("Cache-Control") == "" {
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		w.Header().Set("Content-Security-Policy", sec.DefaultUICSP)
		if req.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write(data)
	}
}
