// Package registry implements a unified, Go-first polyglot package registry
// server for pkg.krewire.com/<lang>/ supporting Go vanity imports, npm metadata,
// Cargo sparse index, Composer packages.json, PEP 503 Python simple index, a
// unified /v1/index.json consumed by krew add/publish, and an HTML index at /.
package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strings"
)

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
	Shasum      string `json:"shasum,omitempty"`
	Integrity   string `json:"integrity,omitempty"`
	Description string `json:"description,omitempty"`
}

// Config configures the registry HTTP server.
type Config struct {
	Domain        string
	StylesCSS     string
	IndexTemplate string
	FaviconSVG    []byte
	Packages      []Package
}

// Server serves all polyglot registry protocols over a single http.Handler.
type Server struct {
	domain     string
	stylesCSS  string
	stylesPath string
	indexTmpl  *template.Template
	faviconSVG []byte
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
	var tmpl *template.Template
	if cfg.IndexTemplate != "" {
		tmpl = template.Must(template.New("index.kiw").Parse(cfg.IndexTemplate))
	}
	return &Server{
		domain:     domain,
		stylesCSS:  cfg.StylesCSS,
		stylesPath: stylesPath,
		indexTmpl:  tmpl,
		faviconSVG: cfg.FaviconSVG,
		packages:   pkgs,
	}
}

// ServeHTTP routes requests across the HTML index, unified JSON index, and native language protocols.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case p == "/" || p == "/index.html":
		s.handleIndex(w, r)
	case p == "/favicon.svg" && len(s.faviconSVG) > 0:
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(s.faviconSVG)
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
	case strings.HasPrefix(p, "/ts/"), strings.HasPrefix(p, "/npm/"):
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
		key   string
		label string
		hint  string
	}
	order := []langMeta{
		{"go", "Go Modules", "go get pkg.krewire.com/go/<package>"},
		{"npm", "TypeScript / npm", "@krewire:registry=https://pkg.krewire.com/ts/"},
		{"rs", "Rust Crates", "sparse+https://pkg.krewire.com/rs/index/"},
		{"php", "PHP Composer", "https://pkg.krewire.com/php/packages.json"},
		{"py", "Python Packages", "https://pkg.krewire.com/py/simple/"},
	}

	grouped := make(map[string][]Package)
	for _, pkg := range s.packages {
		k := strings.ToLower(pkg.Lang)
		grouped[k] = append(grouped[k], pkg)
	}

	type filterView struct {
		Key    string
		Label  string
		Count  int
		Active bool
	}
	type pkgView struct {
		Name        string
		Version     string
		Description string
		RepoURL     string
		Install     string
	}
	type sectionView struct {
		Label    string
		Hint     string
		Count    int
		Packages []pkgView
	}

	var filters []filterView
	var sections []sectionView
	for _, lm := range order {
		pkgs := grouped[lm.key]
		if len(pkgs) == 0 {
			continue
		}
		filters = append(filters, filterView{
			Key:    lm.key,
			Label:  lm.label,
			Count:  len(pkgs),
			Active: langFilter == lm.key,
		})
		if langFilter != "" && langFilter != lm.key {
			continue
		}
		var views []pkgView
		for _, pkg := range pkgs {
			views = append(views, pkgView{
				Name:        pkg.Name,
				Version:     pkg.Version,
				Description: pkg.Description,
				RepoURL:     pkg.RepoURL,
				Install:     installCommand(pkg),
			})
		}
		sections = append(sections, sectionView{
			Label:    lm.label,
			Hint:     lm.hint,
			Count:    len(pkgs),
			Packages: views,
		})
	}

	if s.indexTmpl == nil {
		writeJSON(w, http.StatusOK, map[string]any{"domain": s.domain, "packages": s.packages})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.indexTmpl.Execute(w, map[string]any{
		"Domain":     s.domain,
		"StylesPath": s.stylesPath,
		"ActiveLang": langFilter,
		"TotalCount": len(s.packages),
		"Filters":    filters,
		"Sections":   sections,
	})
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
	rawPath := r.URL.EscapedPath()
	if rawPath == "" {
		rawPath = r.URL.Path
	}
	name := strings.TrimPrefix(rawPath, "/ts/")
	if name == rawPath {
		name = strings.TrimPrefix(rawPath, "/npm/")
	}
	name = strings.Trim(name, "/")
	if unescaped, err := url.PathUnescape(name); err == nil {
		name = unescaped
	}
	versions := make(map[string]any)
	latest := ""
	desc := ""
	for _, pkg := range s.packages {
		if pkg.Lang == "npm" && pkg.Name == name {
			dist := map[string]any{
				"tarball": pkg.TarballURL,
			}
			if pkg.Shasum != "" {
				dist["shasum"] = pkg.Shasum
			}
			if pkg.Integrity != "" {
				dist["integrity"] = pkg.Integrity
			}
			versions[pkg.Version] = map[string]any{
				"name":        pkg.Name,
				"version":     pkg.Version,
				"description": pkg.Description,
				"dist":        dist,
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
