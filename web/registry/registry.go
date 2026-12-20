// Package registry implements a unified, pure-Go polyglot package registry
// server for pkg.krewire.com/<lang>/ supporting Go vanity imports, npm metadata,
// Cargo sparse index, Composer packages.json, PEP 503 Python simple index, a
// unified /v1/index.json consumed by krew add/publish, and an HTML index at /.
package registry

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
)

//go:embed favicon.svg
var faviconSVG []byte

// DefaultDomain is the canonical host for the unified polyglot registry.
const DefaultDomain = "pkg.krewire.com"

// Package describes a single published package in the unified registry index.
type Package struct {
	Lang        string `json:"lang"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	RepoURL     string `json:"repo_url"`
	ImportPath  string `json:"import_path,omitempty"`
	TarballURL  string `json:"tarball_url,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Description string `json:"description,omitempty"`
}

// Config configures the registry HTTP server.
type Config struct {
	Domain    string
	StylesCSS string
	Packages  []Package
}

// Server serves all polyglot registry protocols over a single http.Handler.
type Server struct {
	domain     string
	stylesCSS  string
	stylesPath string
	packages   []Package
}

// NewServer constructs a unified registry Server.
func NewServer(cfg Config) *Server {
	domain := strings.TrimSpace(cfg.Domain)
	if domain == "" {
		domain = DefaultDomain
	}
	pkgs := make([]Package, len(cfg.Packages))
	copy(pkgs, cfg.Packages)
	stylesPath := ""
	if cfg.StylesCSS != "" {
		sum := sha256.Sum256([]byte(cfg.StylesCSS))
		stylesPath = "/assets/krewire." + hex.EncodeToString(sum[:4]) + ".css"
	}
	return &Server{domain: domain, stylesCSS: cfg.StylesCSS, stylesPath: stylesPath, packages: pkgs}
}

// ServeHTTP routes requests across the HTML index, unified JSON index, and native language protocols.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case p == "/" || p == "/index.html":
		s.handleIndex(w, r)
	case p == "/favicon.svg":
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(faviconSVG)
	case s.stylesPath != "" && p == s.stylesPath:
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		_, _ = w.Write([]byte(s.stylesCSS))
	case p == "/assets/krewire.css" && s.stylesCSS != "":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(s.stylesCSS))
	case p == "/healthz":
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "domain": s.domain, "packages": len(s.packages)})
	case p == "/v1/index.json":
		writeJSON(w, http.StatusOK, map[string]any{"domain": s.domain, "packages": s.packages})
	case strings.HasPrefix(p, "/go/"):
		s.handleGoVanity(w, r)
	case strings.HasPrefix(p, "/npm/"):
		s.handleNPM(w, r)
	case p == "/rs/index/config.json":
		s.handleCargoConfig(w)
	case p == "/php/packages.json":
		s.handleComposer(w)
	case p == "/py/simple" || p == "/py/simple/":
		s.handlePyPISimpleIndex(w)
	case strings.HasPrefix(p, "/py/simple/"):
		s.handlePyPISimplePackage(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	langFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	type langMeta struct {
		key      string
		label    string
		hint     string
		endpoint string
	}
	order := []langMeta{
		{"go", "Go Modules", "go get pkg.krewire.com/go/<package>", "/go/"},
		{"npm", "TypeScript / npm", "@krewire:registry=https://pkg.krewire.com/npm/", "/npm/"},
		{"rs", "Rust Crates", "sparse+https://pkg.krewire.com/rs/index/", "/rs/index/config.json"},
		{"php", "PHP Composer", "https://pkg.krewire.com/php/packages.json", "/php/packages.json"},
		{"py", "Python Packages", "https://pkg.krewire.com/py/simple/", "/py/simple/"},
	}

	grouped := make(map[string][]Package)
	for _, pkg := range s.packages {
		k := strings.ToLower(pkg.Lang)
		grouped[k] = append(grouped[k], pkg)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`)
	fmt.Fprintf(&b, `<title>Krewire Package Registry — %s</title><link rel="icon" type="image/svg+xml" href="/favicon.svg">`, html.EscapeString(s.domain))
	if s.stylesPath != "" {
		fmt.Fprintf(&b, `<link rel="stylesheet" href="%s">`, s.stylesPath)
	}
	b.WriteString(`</head><body class="min-h-screen flex flex-col">`)
	b.WriteString(`<header class="border-b px-4 sm:px-6 lg:px-8 py-4"><div class="w-full max-w-[1920px] mx-auto flex items-center justify-between gap-4 flex-wrap">`)
	b.WriteString(`<a href="/" class="flex items-center gap-2 font-bold text-lg"><img src="/favicon.svg" alt="Krewire" width="28" height="28"><strong>Krewire</strong><span class="badge badge-primary">Registry</span></a>`)
	b.WriteString(`<nav class="flex items-center gap-2 flex-wrap text-sm">`)
	allCls := "btn btn-outline btn-sm"
	if langFilter == "" {
		allCls = "btn btn-primary btn-sm"
	}
	fmt.Fprintf(&b, `<a href="/" class="%s">All (%d)</a>`, allCls, len(s.packages))
	for _, lm := range order {
		cnt := len(grouped[lm.key])
		if cnt == 0 {
			continue
		}
		cls := "btn btn-outline btn-sm"
		if langFilter == lm.key {
			cls = "btn btn-primary btn-sm"
		}
		fmt.Fprintf(&b, `<a href="/?lang=%s" class="%s">%s (%d)</a>`, lm.key, cls, html.EscapeString(lm.label), cnt)
	}
	b.WriteString(`</nav></div></header>`)

	b.WriteString(`<main class="flex-1 w-full max-w-[1920px] mx-auto px-4 sm:px-6 lg:px-8 py-10 grid gap-10">`)
	fmt.Fprintf(&b, `<section class="grid gap-3"><h1 class="text-4xl font-bold tracking-tight">Krewire Package Registry</h1><p class="text-muted">Official packages for every language in the Krewire ecosystem — install directly with your native package manager.</p></section>`)

	for _, lm := range order {
		pkgs := grouped[lm.key]
		if len(pkgs) == 0 {
			continue
		}
		if langFilter != "" && langFilter != lm.key {
			continue
		}
		b.WriteString(`<section class="grid gap-4">`)
		fmt.Fprintf(&b, `<div class="flex items-center justify-between gap-4 flex-wrap border-b pb-3"><div class="flex items-center gap-3"><h2 class="text-2xl font-bold">%s</h2><span class="badge badge-primary">%d</span></div><code class="text-xs text-muted">%s</code></div>`,
			html.EscapeString(lm.label), len(pkgs), html.EscapeString(lm.hint))
		b.WriteString(`<div class="grid gap-4 grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 2xl:grid-cols-6">`)
		for _, pkg := range pkgs {
			install := installCommand(pkg)
			sourceLink := ""
			if pkg.RepoURL != "" {
				sourceLink = fmt.Sprintf(`<a href="%s" target="_blank" rel="noopener" class="text-xs font-semibold hover:underline">Source ↗</a>`, html.EscapeString(pkg.RepoURL))
			}
			fmt.Fprintf(&b, `<article class="card p-5 grid gap-3"><div class="flex items-center justify-between gap-2"><span class="badge badge-neutral">%s</span>%s</div><h3 class="font-bold text-base break-all">%s</h3><p class="text-sm text-muted">%s</p><pre class="text-xs font-mono p-2 rounded border overflow-x-auto"><code>%s</code></pre></article>`,
				html.EscapeString(pkg.Version),
				sourceLink,
				html.EscapeString(pkg.Name),
				html.EscapeString(pkg.Description),
				html.EscapeString(install),
			)
		}
		b.WriteString(`</div></section>`)
	}

	b.WriteString(`</main>`)
	b.WriteString(`<footer class="footer border-t py-6 px-6 text-center text-xs text-muted">`)
	b.WriteString(`<a href="https://krewire.com/">Krewire</a> · <a href="https://krewire.com/docs">Docs</a> · <a href="/v1/index.json">JSON Index</a>`)
	b.WriteString(`</footer></body></html>`)
	_, _ = w.Write([]byte(b.String()))
}

func installCommand(pkg Package) string {
	switch pkg.Lang {
	case "go":
		target := pkg.ImportPath
		if target == "" {
			target = pkg.Name
		}
		return "go get " + target + "@" + pkg.Version
	case "npm":
		return "npm install " + pkg.Name
	case "rs":
		return "cargo add " + pkg.Name
	case "php":
		return "composer require " + pkg.Name
	case "py":
		return "pip install " + pkg.Name
	default:
		return "krew add " + pkg.Name
	}
}

func (s *Server) handleGoVanity(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/go/")
	sub = strings.Trim(sub, "/")
	if sub == "" {
		http.NotFound(w, r)
		return
	}
	importPath := s.domain + "/go/" + sub
	repoURL := "https://github.com/krewire/go"
	for _, pkg := range s.packages {
		if pkg.Lang == "go" && (pkg.ImportPath == importPath || pkg.Name == sub) && pkg.RepoURL != "" {
			repoURL = pkg.RepoURL
			break
		}
	}
	escImport := html.EscapeString(importPath)
	escRepo := html.EscapeString(repoURL)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="go-import" content="%s git %s.git"><meta name="go-source" content="%s %s %s/tree/main{/dir} %s/blob/main{/dir}/{file}#L{line}"></head><body><code>go get %s</code></body></html>`,
		escImport, escRepo, escImport, escRepo, escRepo, escRepo, escImport)
}

func (s *Server) handleNPM(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/npm/")
	name = strings.Trim(name, "/")
	versions := make(map[string]any)
	latest := ""
	desc := ""
	for _, pkg := range s.packages {
		if pkg.Lang == "npm" && pkg.Name == name {
			versions[pkg.Version] = map[string]any{
				"name":        pkg.Name,
				"version":     pkg.Version,
				"description": pkg.Description,
				"dist": map[string]any{
					"tarball": pkg.TarballURL,
				},
			}
			latest = pkg.Version
			desc = pkg.Description
		}
	}
	if len(versions) == 0 {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":        name,
		"description": desc,
		"dist-tags":   map[string]string{"latest": latest},
		"versions":    versions,
	})
}

func (s *Server) handleCargoConfig(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]string{
		"dl":  "https://" + s.domain + "/rs/crates/{crate}/{version}/download",
		"api": "https://" + s.domain + "/rs",
	})
}

func (s *Server) handleComposer(w http.ResponseWriter) {
	pkgs := make(map[string]map[string]any)
	for _, pkg := range s.packages {
		if pkg.Lang != "php" {
			continue
		}
		if pkgs[pkg.Name] == nil {
			pkgs[pkg.Name] = make(map[string]any)
		}
		pkgs[pkg.Name][pkg.Version] = map[string]any{
			"name":        pkg.Name,
			"version":     pkg.Version,
			"description": pkg.Description,
			"source": map[string]string{
				"type":      "git",
				"url":       pkg.RepoURL,
				"reference": pkg.Version,
			},
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"packages": pkgs})
}

func (s *Server) handlePyPISimpleIndex(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html><body>")
	seen := make(map[string]bool)
	for _, pkg := range s.packages {
		if pkg.Lang != "py" || seen[pkg.Name] {
			continue
		}
		seen[pkg.Name] = true
		esc := html.EscapeString(pkg.Name)
		fmt.Fprintf(&b, `<a href="/py/simple/%s/">%s</a>`, esc, esc)
	}
	b.WriteString("</body></html>")
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handlePyPISimplePackage(w http.ResponseWriter, r *http.Request) {
	name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/py/simple/"), "/")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html><body>")
	found := false
	for _, pkg := range s.packages {
		if pkg.Lang != "py" || pkg.Name != name {
			continue
		}
		found = true
		url := pkg.TarballURL
		if pkg.SHA256 != "" {
			url += "#sha256=" + pkg.SHA256
		}
		fmt.Fprintf(&b, `<a href="%s">%s-%s.tar.gz</a>`, html.EscapeString(url), html.EscapeString(pkg.Name), html.EscapeString(pkg.Version))
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	b.WriteString("</body></html>")
	_, _ = w.Write([]byte(b.String()))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
