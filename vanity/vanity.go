// Package vanity provides a pure-Go stdlib HTTP handler for Go vanity import
// paths (go-import and go-source meta tags), such as go.krewire.com.
package vanity

import (
	"html"
	"net/http"
	"strings"
)

// Mapping defines a vanity import prefix mapped to a source repository.
type Mapping struct {
	// Prefix is the vanity import root, e.g. "go.krewire.com" or "go.krewire.com/hub".
	Prefix string
	// VCS is the version control system, defaulting to "git".
	VCS string
	// RepoURL is the repository clone URL, e.g. "https://github.com/krewire/krewire".
	RepoURL string
	// Branch is the default branch used in go-source links, defaulting to "main".
	Branch string
	// DocsBase is the optional redirect base for human browsers (e.g. "https://pkg.go.dev/").
	DocsBase string
}

// Handler serves Go vanity import meta tags for ?go-get=1 requests and
// redirects human browser requests to documentation.
type Handler struct {
	mappings []Mapping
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

// DefaultKrewireHandler returns a Handler preconfigured for go.krewire.com.
func DefaultKrewireHandler() *Handler {
	return NewHandler(
		Mapping{
			Prefix:   "go.krewire.com/hub",
			RepoURL:  "https://github.com/krewire/hub",
			DocsBase: "https://pkg.go.dev/",
		},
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
			Prefix:   "go.krewire.com",
			RepoURL:  "https://github.com/krewire/krewire",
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

	if r.URL.Query().Get("go-get") != "1" && m.DocsBase != "" {
		target := strings.TrimRight(m.DocsBase, "/") + "/" + importPath
		http.Redirect(w, r, target, http.StatusFound)
		return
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
