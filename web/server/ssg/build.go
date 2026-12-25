package ssg

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pkg.krewire.com/go/web/assets"
)

// Build renders every page and writes the site into outDir. It returns the
// paths of the files created, relative to outDir.
func (s *Site) Build(outDir string) ([]string, error) {
	// Run the asset pipeline first so fingerprinted assets and the manifest
	// exist before templates (and the asset() helper) are prepared.
	if len(s.pipeline) > 0 {
		res, err := RunPipeline(s.assets, s.pipeline)
		if err != nil {
			return nil, err
		}
		s.assets = res.Assets
		s.manifest = res.Manifest
	}

	if err := s.prepare(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.used = map[string]bool{}
	s.mu.Unlock()

	var created []string
	for _, p := range s.pages {
		body, err := s.renderPage(p)
		if err != nil {
			return nil, err
		}
		rel := pageRelPath(p.Path)
		out := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
			return nil, err
		}
		created = append(created, rel)
	}

	if rel, err := s.writeDefaultNotFound(outDir); err != nil {
		return nil, err
	} else if rel != "" {
		created = append(created, rel)
	}

	created = append(created, s.writeAssets(outDir)...)

	// In bundle mode, re-run bundle generation after plugins may have emitted output
	if s.auto.bundle {
		s.WriteBundleAssets(outDir)
	}

	return created, nil
}

// BuildIncremental renders only the pages whose dependency signatures changed
// since the last build, persisting a dependency graph to .krewire/build/cache
// for fast dev loops and CI (KWF-99A63). When force is true, or the cache is
// missing/corrupt/theme-changed, it performs a full rebuild. Deleted pages have
// their output removed.
func (s *Site) BuildIncremental(outDir string, force bool) ([]string, error) {
	if len(s.pipeline) > 0 {
		res, err := RunPipeline(s.assets, s.pipeline)
		if err != nil {
			return nil, err
		}
		s.assets = res.Assets
		s.manifest = res.Manifest
	}
	if err := s.prepare(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.used = map[string]bool{}
	s.mu.Unlock()

	cacheDir := buildCacheDir(outDir)
	prev := loadDepGraph(cacheDir)
	themeHash := s.themeHash()
	rebuildAll := force || prev == nil || prev.Version != depGraphVersion || prev.ThemeHash != themeHash

	var created []string
	newRoutes := make(map[string]bool, len(s.pages))
	for _, p := range s.pages {
		newRoutes[p.Path] = true
		rel := pageRelPath(p.Path)
		deps, err := s.pageDeps(p)
		if err != nil {
			return nil, err
		}
		sig := pageSig(deps, themeHash)
		skip := false
		if !rebuildAll {
			if node, ok := prev.Pages[p.Path]; ok && node.Sig == sig && node.OutRel == rel {
				if fileExists(filepath.Join(outDir, filepath.FromSlash(rel))) {
					skip = true
				}
			}
		}
		if skip {
			continue
		}
		body, err := s.renderPage(p)
		if err != nil {
			return nil, err
		}
		out := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
			return nil, err
		}
		created = append(created, rel)
	}

	// Remove output of pages that no longer exist.
	if prev != nil {
		for route, node := range prev.Pages {
			if !newRoutes[route] {
				_ = os.Remove(filepath.Join(outDir, filepath.FromSlash(node.OutRel)))
			}
		}
	}

	if rel, err := s.writeDefaultNotFound(outDir); err != nil {
		return nil, err
	} else if rel != "" {
		created = append(created, rel)
	}

	created = append(created, s.writeAssets(outDir)...)

	g := &depGraph{Version: depGraphVersion, ThemeHash: themeHash, Pages: map[string]*pageNode{}}
	for _, p := range s.pages {
		deps, _ := s.pageDeps(p)
		g.Pages[p.Path] = &pageNode{OutRel: pageRelPath(p.Path), Sig: pageSig(deps, themeHash)}
	}
	if err := g.save(cacheDir); err != nil {
		return nil, err
	}
	return created, nil
}

// buildCacheDir resolves the build cache directory for an SSG output path.
// Both .krewire/build and .krewire/build/<env> share .krewire/build/cache.
func buildCacheDir(outDir string) string {
	cleaned := filepath.Clean(outDir)
	if filepath.Base(cleaned) == "build" {
		return filepath.Join(cleaned, "cache")
	}
	return filepath.Join(filepath.Dir(cleaned), "cache")
}

// writeAssets emits the collected CSS, every registered asset, and the asset
// manifest. It is shared by Build and BuildIncremental.
func (s *Site) writeAssets(outDir string) []string {
	var created []string
	if !s.auto.bundle {
		if css := s.collectedCSS(); css != "" {
			rel := "assets/style.css"
			out := filepath.Join(outDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err == nil {
				if werr := os.WriteFile(out, []byte(css), 0o644); werr == nil {
					created = append(created, rel)
				}
			}
		}
	}
	names := make([]string, 0, len(s.assets))
	for name := range s.assets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		// Declared assets are produced outside the build (plugins write them
		// straight into outDir). Writing the in-repo source here would clobber
		// the plugin's artifact, so Build leaves them alone.
		if s.declared[name] {
			continue
		}
		rel := cleanAssetPath(name)
		if s.auto.bundle && !s.scriptAssets[name] {
			ext := strings.ToLower(filepath.Ext(rel))
			if strings.HasPrefix(rel, "assets/") && (ext == ".css" || ext == ".js") {
				if rel != assets.DefaultCSSBundlePath && rel != assets.DefaultJSBundlePath {
					continue
				}
			}
		}
		out := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return created
		}
		if err := os.WriteFile(out, []byte(s.assets[name]), 0o644); err != nil {
			return created
		}
		created = append(created, rel)
	}
	if s.hasFrameworkMounts() && s.assets[DefaultIslandsAssetPath] == "" && !s.declared[DefaultIslandsAssetPath] {
		rel := cleanAssetPath(DefaultIslandsAssetPath)
		out := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err == nil {
			if werr := os.WriteFile(out, []byte(DefaultIslandsScript), 0o644); werr == nil {
				created = append(created, rel)
			}
		}
	}
	if len(s.manifest) > 0 {
		if mb, err := json.MarshalIndent(s.manifest, "", "  "); err == nil {
			rel := "manifest.json"
			out := filepath.Join(outDir, rel)
			if werr := os.WriteFile(out, append(mb, '\n'), 0o644); werr == nil {
				created = append(created, rel)
			}
		}
	}
	if s.auto.bundle {
		created = append(created, s.WriteBundleAssets(outDir)...)
	}
	return created
}

// WriteBundleAssets concatenates all eligible CSS and JS assets in resolved plan order
// into assets/krewire.css and assets/krewire.js using the assets.Bundler.
func (s *Site) WriteBundleAssets(outDir string) []string {
	var cssItems []assets.BundleItem
	var jsItems []assets.BundleItem

	for _, a := range s.rawInjectedPlan() {
		content := s.assetContent(a.name, outDir)
		if strings.TrimSpace(content) == "" {
			continue
		}
		switch a.kind {
		case AssetCSS:
			cssItems = append(cssItems, assets.BundleItem{Path: a.name, Content: content})
		case AssetJS:
			jsItems = append(jsItems, assets.BundleItem{Path: a.name, Content: content})
		}
	}

	bundler := assets.NewBundler(assets.WithMinify(s.auto.minify))
	res := &assets.BundleResult{
		CSSContent: bundler.BundleCSS(cssItems),
		JSContent:  bundler.BundleJS(jsItems),
		CSSPath:    assets.DefaultCSSBundlePath,
		JSPath:     assets.DefaultJSBundlePath,
	}

	created, _ := bundler.WriteToDir(res, outDir)

	// Clean up intermediate or loose CSS/JS assets from outDir that have been
	// bundled. Declared assets are owned by the plugin that produced them, so
	// Build leaves them in place; deleting one here would make a later bundle
	// pass fall back to the in-repo source.
	for _, item := range append(cssItems, jsItems...) {
		if s.declared[item.Path] {
			continue
		}
		if item.Path != assets.DefaultCSSBundlePath && item.Path != assets.DefaultJSBundlePath {
			_ = os.Remove(filepath.Join(outDir, filepath.FromSlash(item.Path)))
		}
	}

	return created
}

// assetContent retrieves the body of an asset for bundling, supporting generated
// scoped styles and assets written to disk by external plugins.
func (s *Site) assetContent(name, outDir string) string {
	if name == DefaultIslandsAssetPath {
		if content, ok := s.assets[name]; ok && content != "" {
			return content
		}
		if outDir != "" {
			if b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(name))); err == nil {
				return string(b)
			}
		}
		return DefaultIslandsScript
	}
	if name == "assets/style.css" {
		collected := s.collectedCSS()
		raw := s.assets[name]
		if collected != "" && raw != "" {
			return collected + "\n" + raw
		}
		if collected != "" {
			return collected
		}
		return raw
	}
	if content, ok := s.assets[name]; ok && content != "" {
		// A declared asset is produced outside the build: the in-repo file is
		// its source (for Tailwind, CSS containing @apply), not its artifact.
		// When the plugin has written the compiled file into outDir, that file
		// is what the bundle must contain.
		if s.declared[name] && outDir != "" {
			if b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(name))); err == nil {
				return string(b)
			}
		}
		return content
	}
	if outDir != "" {
		if b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(name))); err == nil {
			return string(b)
		}
	}
	return ""
}

// Handler returns an HTTP handler serving the site's pages and assets,
// rendered on demand for development.
func (s *Site) Handler() http.Handler {
	if err := s.prepare(); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		})
	}
	// Routes match exactly. A ServeMux pattern such as "/" would match every
	// unknown path and serve the index page with 200, which a static host
	// never does; unknown paths are 404, rendered with the site's own 404
	// page when it defines one ("/404.html" or "/404").
	pages := make(map[string]*Page, 2*len(s.pages))
	for _, p := range s.pages {
		pages[p.Path] = p
	}
	// The emitted file names ("/" -> index.html, "/about" -> about.html)
	// resolve too, so preview URLs match what a static host serves.
	for _, p := range s.pages {
		alias := p.Path + ".html"
		if p.Path == "/" {
			alias = "/index.html"
		}
		if !strings.HasSuffix(p.Path, ".html") {
			if _, taken := pages[alias]; !taken {
				pages[alias] = p
			}
		}
	}
	notFound := pages["/404.html"]
	if notFound == nil {
		notFound = pages["/404"]
	}
	render := func(w http.ResponseWriter, p *Page, status int) {
		body, err := s.renderPage(p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if body, ok := s.assets[strings.TrimPrefix(path, "/")]; ok && path != "/" {
			http.ServeContent(w, r, path, time.Time{}, strings.NewReader(body))
			return
		}
		// The collected component CSS is generated, not registered; serve it
		// like Build writes it so previewed pages are styled.
		if path == "/assets/style.css" && !s.auto.bundle {
			if css := s.assetContent("assets/style.css", ""); css != "" {
				http.ServeContent(w, r, path, time.Time{}, strings.NewReader(css))
				return
			}
		}
		if p, ok := pages[path]; ok {
			render(w, p, http.StatusOK)
			return
		}
		if notFound != nil {
			render(w, notFound, http.StatusNotFound)
			return
		}
		http.NotFound(w, r)
	})
}

// RenderPage renders a page's root component inside its layout as a complete
// HTML document. It is the shared render path used by both live SSR and
// static export, guaranteeing identical output for identical input.
func (s *Site) RenderPage(p *Page) (string, error) {
	if err := s.prepare(); err != nil {
		return "", err
	}
	return s.renderPage(p)
}
