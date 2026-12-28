package ssg

import (
	"bytes"
	_ "embed"
	"path"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// DefaultIslandsAssetPath is the logical asset path where the client island loader
// is served and written.
const DefaultIslandsAssetPath = "assets/kui-islands.js"

// IslandsConfig configures client island hydration for modular frontend frameworks
// (Svelte, Vue, React, etc.).
type IslandsConfig struct {
	// Enabled forces the client island loader script to be injected even on pages
	// with no static framework mount markers (e.g. for dynamic client-side islands).
	Enabled bool `yaml:"enabled"`
	// LoaderURL specifies a custom loader script URL, overriding DefaultIslandsAssetPath.
	LoaderURL string `yaml:"loader_url"`
}

// Islands configures client island hydration on the site.
func (s *Site) Islands(config IslandsConfig) *Site {
	s.islands = config
	return s
}

// hasFrameworkMounts reports whether any page or layout contains framework mount markers.
func (s *Site) hasFrameworkMounts() bool {
	if s.islands.Enabled || s.hasIslandsEmitted {
		return true
	}
	fwAttr := "data-" + s.prefix + "framework"
	for _, p := range s.pages {
		if l, ok := s.layouts[p.Layout]; ok && strings.Contains(l.Body, fwAttr) {
			return true
		}
		if c, ok := s.comps[p.Root]; ok && strings.Contains(c.Body, fwAttr) {
			return true
		}
	}
	return false
}

// injectIslandsLoader appends the client island loader module script before </body>.
func (s *Site) injectIslandsLoader(doc string) string {
	loaderURL := s.islands.LoaderURL
	if loaderURL == "" {
		loaderURL = s.asset(DefaultIslandsAssetPath)
	}

	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		return doc
	}
	bodyNode := findElement(root, "body")
	if bodyNode == nil {
		return doc
	}
	referenced := referencedAssets(root)

	// Inject kui-islands.js if not already present
	if !referenced[loaderURL] && !referenced[path.Base(loaderURL)] {
		bodyNode.AppendChild(&html.Node{
			Type:     html.ElementNode,
			Data:     "script",
			DataAtom: atom.Script,
			Attr: []html.Attribute{
				{Key: "type", Val: "module"},
				{Key: "src", Val: loaderURL},
			},
		})
	}

	var buf bytes.Buffer
	if err := html.Render(&buf, root); err != nil {
		return doc
	}
	return buf.String()
}

// DefaultIslandsScript is the vanilla ES-module island hydration runtime script
// supporting Svelte 5/4, Vue 3, and custom framework adapters with progressive
// hydration schedules (load, idle, visible, media).
//
//go:embed islands.js
var DefaultIslandsScript string
