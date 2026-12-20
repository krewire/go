// Package registry implements a unified, pure-Go polyglot package registry
// server for pkg.krewire.com/<lang>/ supporting Go vanity imports, npm metadata,
// Cargo sparse index, Composer packages.json, PEP 503 Python simple index, and
// a unified /v1/index.json consumed by krew add and krew publish.
package registry

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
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
	Description string `json:"description,omitempty"`
}

// Config configures the registry HTTP server.
type Config struct {
	Domain   string
	Packages []Package
}

// Server serves all polyglot registry protocols over a single http.Handler.
type Server struct {
	domain   string
	packages []Package
}

// NewServer constructs a unified registry Server.
func NewServer(cfg Config) *Server {
	domain := strings.TrimSpace(cfg.Domain)
	if domain == "" {
		domain = DefaultDomain
	}
	pkgs := make([]Package, len(cfg.Packages))
	copy(pkgs, cfg.Packages)
	return &Server{domain: domain, packages: pkgs}
}

// ServeHTTP routes requests across unified JSON index and native language protocols.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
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
