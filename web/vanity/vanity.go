// Package vanity provides a pure-Go stdlib HTTP handler for Go vanity import
// paths (go-import and go-source meta tags) and a lightweight package registry
// index for go.krewire.com.
package vanity

import (
	"encoding/json"
	"html"
	"net/http"
	"sort"
	"strings"
)

// Mapping defines a vanity import prefix mapped to a source repository.
type Mapping struct {
	// Prefix is the vanity import root, e.g. "go.krewire.com" or "go.krewire.com/ui".
	Prefix string
	// VCS is the version control system, defaulting to "git".
	VCS string
	// RepoURL is the repository clone URL, e.g. "https://github.com/krewire/go".
	RepoURL string
	// Branch is the default branch used in go-source links, defaulting to "main".
	Branch string
	// DocsBase is the optional redirect base for human browsers (e.g. "https://pkg.go.dev/").
	DocsBase string
}

// ModuleEntry describes a registered Go module served by the package registry.
type ModuleEntry struct {
	Path     string `json:"path"`
	Category string `json:"category"`
	Version  string `json:"version"`
}

// Handler serves Go vanity import meta tags for ?go-get=1 requests,
// redirects human browser module requests to documentation, and optionally
// serves a package registry index at /, /api/v1/modules, and /healthz.
type Handler struct {
	mappings []Mapping
	modules  []ModuleEntry
}

// NewHandler constructs a Handler from one or more Prefix -> RepoURL mappings.
// Longer prefixes are matched first.
func NewHandler(mappings ...Mapping) *Handler {
	cp := make([]Mapping, len(mappings))
	copy(cp, mappings)
	for i := range cp {
		if cp[i].VCS == "" {
			cp[i].VCS = "git"
		}
		if cp[i].Branch == "" {
			cp[i].Branch = "main"
		}
		cp[i].Prefix = strings.TrimSuffix(cp[i].Prefix, "/")
		cp[i].RepoURL = strings.TrimSuffix(cp[i].RepoURL, "/")
	}
	// Sort longest prefix first for deterministic most-specific matching.
	for i := 0; i < len(cp); i++ {
		for j := i + 1; j < len(cp); j++ {
			if len(cp[j].Prefix) > len(cp[i].Prefix) {
				cp[i], cp[j] = cp[j], cp[i]
			}
		}
	}
	return &Handler{mappings: cp}
}

// WithModules returns a shallow copy of h configured with the given module catalog
// for the registry index page and /api/v1/modules JSON endpoint.
func (h *Handler) WithModules(modules []ModuleEntry) *Handler {
	cp := make([]ModuleEntry, len(modules))
	copy(cp, modules)
	sort.Slice(cp, func(i, j int) bool {
		return cp[i].Path < cp[j].Path
	})
	return &Handler{
		mappings: h.mappings,
		modules:  cp,
	}
}

// DefaultKrewireHandler returns a Handler preconfigured for go.krewire.com.
func DefaultKrewireHandler() *Handler {
	return NewHandler(
		Mapping{
			Prefix:   "go.krewire.com/ui",
			RepoURL:  "https://github.com/krewire/ui",
			DocsBase: "https://pkg.go.dev/",
		},
		Mapping{
			Prefix:   "go.krewire.com/tui",
			RepoURL:  "https://github.com/krewire/tui",
			DocsBase: "https://pkg.go.dev/",
		},
		Mapping{
			Prefix:   "go.krewire.com/agent",
			RepoURL:  "https://github.com/krewire/agent",
			DocsBase: "https://pkg.go.dev/",
		},
		Mapping{
			Prefix:   "go.krewire.com/krew",
			RepoURL:  "https://github.com/krewire/krew",
			DocsBase: "https://pkg.go.dev/",
		},
		Mapping{
			Prefix:   "go.krewire.com",
			RepoURL:  "https://github.com/krewire/go",
			DocsBase: "https://pkg.go.dev/",
		},
	)
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if r.URL.Path == "/healthz" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(`{"status":"ok","registry":"go.krewire.com"}`))
		}
		return
	}

	if r.URL.Path == "/api/v1/modules" || r.URL.Path == "/modules.json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"registry": "go.krewire.com",
				"count":    len(h.modules),
				"modules":  h.modules,
			})
		}
		return
	}

	host := r.Host
	if i := strings.Index(host, ":"); i >= 0 {
		host = host[:i]
	}
	importPath := strings.TrimSuffix(host+r.URL.Path, "/")

	m, ok := h.match(importPath, r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}

	if r.URL.Query().Get("go-get") != "1" {
		if r.URL.Path == "/" && len(h.modules) > 0 {
			h.serveRegistryIndex(w, r)
			return
		}
		if m.DocsBase != "" {
			target := strings.TrimRight(m.DocsBase, "/") + "/" + importPath
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
	}

	prefix := html.EscapeString(m.Prefix)
	vcs := html.EscapeString(m.VCS)
	repo := html.EscapeString(m.RepoURL)
	branch := html.EscapeString(m.Branch)

	body := "<!doctype html><html><head><meta charset=\"utf-8\">" +
		"<meta name=\"go-import\" content=\"" + prefix + " " + vcs + " " + repo + "\">" +
		"<meta name=\"go-source\" content=\"" + prefix + " " + repo + " " + repo + "/tree/" + branch + "{/dir} " + repo + "/blob/" + branch + "{/dir}/{file}#L{line}\">" +
		"</head><body>go get " + html.EscapeString(importPath) + "</body></html>"

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

func (h *Handler) serveRegistryIndex(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`)
	b.WriteString(`<title>go.krewire.com — Krewire Go Package Registry</title>`)
	b.WriteString(`<style>body{font-family:system-ui,-apple-system,sans-serif;max-width:960px;margin:2rem auto;padding:0 1rem;color:#111;line-height:1.5}h1{margin-bottom:.25rem}code{background:#f3f4f6;padding:.15rem .35rem;border-radius:4px;font-size:.9em}table{width:100%;border-collapse:collapse;margin-top:1rem}th,td{text-align:left;padding:.5rem .75rem;border-bottom:1px solid #e5e7eb}th{font-size:.85rem;text-transform:uppercase;color:#6b7280}</style>`)
	b.WriteString(`</head><body><h1>go.krewire.com</h1><p>Canonical Go Package Registry for the Krewire Ecosystem. Install any module with <code>go get go.krewire.com/&lt;category&gt;/&lt;module&gt;</code>.</p>`)
	b.WriteString(`<table><thead><tr><th>Module</th><th>Category</th><th>Version</th><th>Import</th></tr></thead><tbody>`)
	for _, mod := range h.modules {
		p := html.EscapeString(mod.Path)
		cat := html.EscapeString(mod.Category)
		ver := html.EscapeString(mod.Version)
		b.WriteString(`<tr><td><a href="https://pkg.go.dev/` + p + `">` + p + `</a></td><td>` + cat + `</td><td>` + ver + `</td><td><code>import "` + p + `"</code></td></tr>`)
	}
	b.WriteString(`</tbody></table></body></html>`)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(b.String()))
	}
}

func (h *Handler) match(fullImportPath, reqPath string) (Mapping, bool) {
	for _, m := range h.mappings {
		if fullImportPath == m.Prefix || strings.HasPrefix(fullImportPath, m.Prefix+"/") {
			return m, true
		}
	}
	// Fallback when request Host differs (e.g. localhost or behind reverse proxy):
	// match by path prefix against the root mapping.
	cleanPath := strings.Trim(reqPath, "/")
	for _, m := range h.mappings {
		if _, sub, ok := strings.Cut(m.Prefix, "/"); ok {
			if cleanPath == sub || strings.HasPrefix(cleanPath, sub+"/") {
				return m, true
			}
		}
	}
	if len(h.mappings) > 0 {
		return h.mappings[len(h.mappings)-1], true
	}
	return Mapping{}, false
}
