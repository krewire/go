// Package inertia implements the server-side Inertia.js protocol over
// Go standard net/http, supporting full-page HTML responses, XHR JSON pages,
// partial reloads, shared props, and external redirects.
package inertia

import (
	"encoding/json"
	"html"
	"net/http"
	"strings"
)

// Props holds page properties serialized to the client.
type Props map[string]any

// Page represents the Inertia protocol page object.
type Page struct {
	Component string `json:"component"`
	Props     Props  `json:"props"`
	URL       string `json:"url"`
	Version   string `json:"version"`
}

// Config configures an Inertia renderer.
type Config struct {
	Version   string
	RootTitle string
	Share     func(r *http.Request) Props
}

// Renderer renders Inertia responses over standard net/http.
type Renderer struct {
	cfg Config
}

// New creates an Inertia Renderer.
func New(cfg Config) *Renderer {
	if cfg.RootTitle == "" {
		cfg.RootTitle = "Krewire App"
	}
	return &Renderer{cfg: cfg}
}

// IsInertia reports whether the request carries the X-Inertia header.
func IsInertia(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("X-Inertia"), "true")
}

// Render writes an Inertia JSON response for XHR requests or an HTML root shell
// containing the serialized data-page JSON for initial page loads.
func (rn *Renderer) Render(w http.ResponseWriter, r *http.Request, component string, props Props) error {
	merged := Props{}
	if rn.cfg.Share != nil {
		for k, v := range rn.cfg.Share(r) {
			merged[k] = v
		}
	}
	for k, v := range props {
		merged[k] = v
	}

	// Partial reload filtering when X-Inertia-Partial-Component matches.
	if partial := r.Header.Get("X-Inertia-Partial-Data"); partial != "" &&
		r.Header.Get("X-Inertia-Partial-Component") == component {
		only := make(map[string]struct{})
		for _, k := range strings.Split(partial, ",") {
			if trimmed := strings.TrimSpace(k); trimmed != "" {
				only[trimmed] = struct{}{}
			}
		}
		filtered := Props{}
		for k, v := range merged {
			if _, ok := only[k]; ok {
				filtered[k] = v
			}
		}
		merged = filtered
	}

	page := Page{
		Component: component,
		Props:     merged,
		URL:       r.URL.RequestURI(),
		Version:   rn.cfg.Version,
	}

	w.Header().Set("Vary", "X-Inertia")
	if IsInertia(r) {
		w.Header().Set("X-Inertia", "true")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		return json.NewEncoder(w).Encode(page)
	}

	raw, err := json.Marshal(page)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err = w.Write([]byte("<!doctype html><html><head><meta charset=\"utf-8\"><title>" +
		html.EscapeString(rn.cfg.RootTitle) +
		"</title></head><body><div id=\"app\" data-page=\"" +
		html.EscapeString(string(raw)) +
		"\"></div></body></html>"))
	return err
}

// Location instructs an Inertia client to perform a hard/external redirect.
func Location(w http.ResponseWriter, r *http.Request, url string) {
	if IsInertia(r) {
		w.Header().Set("X-Inertia-Location", url)
		w.WriteHeader(http.StatusConflict)
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
}
