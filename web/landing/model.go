// Package landing stores landing pages as a versioned tree of typed sections
// and renders them on the server (SSR) and at build time (SSG) with the
// section components of krewire/ui (pack "landing").
//
// A page is data, never HTML: every section has a type from a Registry, an
// allow-listed set of props, optional children (for containers) and
// visibility conditions. Validate drops everything outside the allow-list and
// reports structured errors; the Renderer turns a validated page into HTML.
//
// Device visibility is rendered as CSS classes (no device detection), so the
// markup is the same for every user agent. Login visibility is decided on the
// server: sections for members are never sent to anonymous visitors.
//
// Storage sits behind PageStore; this package never imports orm or cloud.
package landing

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/krewire/krewire/web/pixel"
)

// SchemaVersion is the current version of the page data format. Decode
// migrates older pages to it.
const SchemaVersion = 2

// Limits applied by Validate.
const (
	// MaxDepth is the deepest nesting of sections; top-level sections are at
	// depth 1, so containers can nest MaxDepth-1 levels.
	MaxDepth = 6
	// MaxSections caps the number of sections in a page, nested ones included.
	MaxSections = 500
	// MaxChildren caps the direct children of one container.
	MaxChildren = 24
)

// Page is a landing page: metadata plus the section tree.
type Page struct {
	SchemaVersion int    `json:"schemaVersion"`
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Description   string `json:"description,omitempty"`
	Lang          string `json:"lang,omitempty"`
	Theme         Theme  `json:"theme,omitempty"`
	// SEO holds the search and sharing metadata (settings tab "SEO").
	SEO SEO `json:"seo,omitzero"`
	// Global references the store's global settings record (header,
	// footer, contact) the page uses; empty means the store default.
	Global string `json:"global,omitempty"`
	// Pixels are the page-level pixel IDs; empty ones inherit the store
	// default (krewire/krewire#845).
	Pixels   pixel.Set `json:"pixels,omitzero"`
	Sections []Section `json:"sections"`
}

// SEO is the search and sharing metadata of a page. Empty fields fall back
// to the page title and description.
type SEO struct {
	// Title overrides the <title> and og:title.
	Title string `json:"title,omitempty"`
	// Description overrides the meta and og:description.
	Description string `json:"description,omitempty"`
	// Canonical is the canonical URL (absolute http(s) or root-relative).
	Canonical string `json:"canonical,omitempty"`
	// OGImage is the og:image URL (see krewire/krewire#850 for uploads).
	OGImage string `json:"ogImage,omitempty"`
	// NoIndex asks search engines not to index the page.
	NoIndex bool `json:"noindex,omitempty"`
}

// Theme holds the page-wide design tokens. Empty fields inherit the store
// default supplied by a ThemeProvider.
type Theme struct {
	// Width is the content width token: narrow, default, wide or full.
	Width string `json:"width,omitempty"`
	// Font is the font token: sans, serif, mono or display.
	Font string `json:"font,omitempty"`
}

// Section is one node of the section tree.
type Section struct {
	// ID is the section anchor; Validate checks it and the renderer
	// derives one from the tree position when it is empty.
	ID         string         `json:"id,omitempty"`
	Type       string         `json:"type"`
	Props      map[string]any `json:"props,omitempty"`
	Children   []Section      `json:"children,omitempty"`
	Visibility Visibility     `json:"visibility,omitempty"`
}

// Visibility holds the conditions under which a section is shown.
type Visibility struct {
	// Device is all, desktop or mobile. It is rendered as a CSS class, so
	// the HTML does not depend on the device.
	Device string `json:"device,omitempty"`
	// Login is any, member or guest. It is decided on the server.
	Login string `json:"login,omitempty"`
}

// Link kinds.
const (
	LinkHome     = "home"
	LinkPage     = "page"
	LinkProduct  = "product"
	LinkCategory = "category"
	LinkURL      = "url"
)

// Link is a typed link target. Typed kinds are resolved at render time, so
// renaming a page does not break the buttons pointing to it.
type Link struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	URL    string `json:"url,omitempty"`
}

// Viewer is what the server knows about the visitor.
type Viewer struct {
	// Member reports a logged-in visitor.
	Member bool
}

// visible reports whether a section with v is shown to the viewer.
func (v Visibility) visible(viewer Viewer) bool {
	switch v.Login {
	case "member":
		return viewer.Member
	case "guest":
		return !viewer.Member
	default:
		return true
	}
}

// Error is a structured validation error: a JSON Pointer into the page, the
// rule that failed and a message. Agents use Path and Rule to repair a page.
type Error struct {
	Path    string `json:"path"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

func (e Error) Error() string { return e.Path + ": " + e.Rule + ": " + e.Message }

// Errors is a list of validation errors.
type Errors []Error

func (es Errors) Error() string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Error()
	}
	return strings.Join(parts, "; ")
}

// ErrNotFound is returned by a PageStore for a missing or unpublished page.
var ErrNotFound = errors.New("landing: page not found")

// Migration upgrades the raw JSON object of a page from one schema version to
// the next.
type Migration func(page map[string]any) error

// Migrations maps a schema version N to the function that upgrades a page
// from N to N+1.
var Migrations = map[int]Migration{
	1: migrateV1,
}

// Decode parses page JSON of any supported schema version and migrates it to
// SchemaVersion. A missing schemaVersion is read as version 1.
func Decode(data []byte) (Page, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return Page{}, fmt.Errorf("landing: decode page: %w", err)
	}
	if raw == nil {
		return Page{}, errors.New("landing: decode page: not a JSON object")
	}
	v := 1
	if n, ok := raw["schemaVersion"].(float64); ok {
		v = int(n)
	}
	if v < 1 || v > SchemaVersion {
		return Page{}, fmt.Errorf("landing: unsupported schemaVersion %d (current %d)", v, SchemaVersion)
	}
	for ; v < SchemaVersion; v++ {
		m, ok := Migrations[v]
		if !ok {
			return Page{}, fmt.Errorf("landing: no migration from schemaVersion %d", v)
		}
		if err := m(raw); err != nil {
			return Page{}, fmt.Errorf("landing: migrate from schemaVersion %d: %w", v, err)
		}
	}
	raw["schemaVersion"] = SchemaVersion
	b, err := json.Marshal(raw)
	if err != nil {
		return Page{}, err
	}
	var p Page
	if err := json.Unmarshal(b, &p); err != nil {
		return Page{}, fmt.Errorf("landing: decode page: %w", err)
	}
	return p, nil
}

// migrateV1 upgrades a version 1 page. Version 1 kept visibility as the
// section props visibleOn and membersOnly, and links as plain href strings.
func migrateV1(page map[string]any) error {
	secs, _ := page["sections"].([]any)
	return migrateV1Sections(secs)
}

func migrateV1Sections(secs []any) error {
	for _, s := range secs {
		sec, ok := s.(map[string]any)
		if !ok {
			return errors.New("section is not an object")
		}
		props, _ := sec["props"].(map[string]any)
		vis := map[string]any{}
		if props != nil {
			if d, ok := props["visibleOn"].(string); ok {
				vis["device"] = d
				delete(props, "visibleOn")
			}
			if m, ok := props["membersOnly"].(bool); ok {
				if m {
					vis["login"] = "member"
				}
				delete(props, "membersOnly")
			}
			hrefToLink(props)
			for _, v := range props {
				if list, ok := v.([]any); ok {
					for _, it := range list {
						if obj, ok := it.(map[string]any); ok {
							hrefToLink(obj)
						}
					}
				}
			}
		}
		if len(vis) > 0 {
			sec["visibility"] = vis
		}
		children, _ := sec["children"].([]any)
		if err := migrateV1Sections(children); err != nil {
			return err
		}
	}
	return nil
}

// hrefToLink turns a version 1 href (or buttonHref) string into a manual link.
func hrefToLink(obj map[string]any) {
	for _, key := range []string{"href", "buttonHref"} {
		if h, ok := obj[key].(string); ok {
			obj["link"] = map[string]any{"kind": LinkURL, "url": h}
			delete(obj, key)
		}
	}
}
