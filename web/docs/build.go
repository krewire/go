package book

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	defaultInput  = "."
	defaultOutput = ".krewire/build"
	// defaultLang is emitted as <html lang> when Config.Lang is empty.
	defaultLang = "en"
)

// StylesheetName and ScriptName are the unified Krewire UI asset paths
// emitted for standalone books so books and apps share one design system.
const (
	StylesheetName = "assets/krewire.css"
	ScriptName     = "assets/krewire.js"
)

type Config struct {
	// Title is the book title.
	Title string
	// Author is the book author.
	Author string
	// Input is the content directory.
	Input string
	// Output is the destination directory for the exported site.
	Output string
	// BasePath is the URL base the site will be served under, e.g. "/guide/".
	// Generated links and asset references are prefixed accordingly. Defaults
	// to "/".
	BasePath string
	// MountPath places the whole book under a sub-path of the output and the
	// URL space, e.g. "/docs/" exports docs/index.html plus docs/<slug>.html
	// and prefixes every link with /docs/. Unlike BasePath it relocates the
	// exported files, letting a book co-exist with an ssg site in one output
	// (progressive enhancement). Empty mounts at the root.
	MountPath string
	// NoRootTOC suppresses the generated root table-of-contents page so the
	// book does not write index.html at its mount — used when an ssg landing
	// page already owns "/" in a shared output. Chapter pages are unaffected.
	NoRootTOC bool
	// Include holds glob patterns (slash-separated, ** crosses segments)
	// selecting which content files build; nil defaults to "**/*.md".
	// An empty non-nil slice disables inclusion (builds nothing).
	Include []string
	// Exclude holds glob patterns removed after include filtering; nil
	// defaults to README/readme developer notes ("**/README.md",
	// "**/readme.md"). An empty non-nil slice excludes nothing.
	Exclude []string
	// NavLinks are optional extra links rendered in the navbar.
	NavLinks []Link
	// HomeURL is the optional URL the brand logo links to; defaults to "/"
	// when MountPath is set, or BasePath otherwise.
	HomeURL string
	// FooterText is optional text shown in the footer; when empty the footer
	// shows the author copyright instead.
	FooterText string
	// Version is the product version rendered in the page credit line; empty
	// omits it. Sourced from zero-config version or CLI flags by krew build.
	Version string
	// Theme, when non-nil, enables the light/dark theme switcher on every page.
	Theme *Theme
	// ExtraCSS are additional stylesheet URLs linked on every
	// page, in the given order. It lets a book rendered into a shared output
	// adopt the parent site's stylesheets (e.g. tailwind.css, theme.css) so a
	// hybrid site looks identical whether the visitor lands on a landing page
	// or a docs page. Entries are used verbatim, so callers pass a full URL.
	ExtraCSS []string
	// ExtraJS are additional script URLs loaded at the end of <body> on every
	// page, in the given order. Used verbatim like ExtraCSS.
	ExtraJS []string
	// Lang is the BCP-47 language tag emitted as <html lang> on every page
	// (e.g. "en", "id"). Empty defaults to "en" so standalone books stay
	// valid without declaring anything.
	Lang string
	// BrandLogo is an optional image URL for the topbar brand mark.
	BrandLogo string
	// TemplatesDir is an optional directory containing *.tmpl files that
	// override built-in partials (navbar, sidebar, footer, chapter, index).
	TemplatesDir string
	// HideProgress omits course-style lesson counters and completion toggles
	// so reference documentation sites render clean docs chrome.
	HideProgress bool
}

// Build renders the content in config.Input into a static website in
// config.Output and returns the list of created paths, sorted for determinism.
func Build(config Config) ([]string, error) {
	if config.Input == "" {
		config.Input = defaultInput
	}
	if config.Output == "" {
		config.Output = defaultOutput
	}
	mount := normalizeBase(config.MountPath)
	base := config.BasePath
	if mount != "/" {
		if base == "" || base == "/" {
			base = mount
		}
	}
	b, err := loadWithRules(config.Input, config.Title, config.Author, base, config.Include, config.Exclude)
	if err != nil {
		return nil, err
	}
	b.mount = strings.TrimSuffix(mount, "/")
	homeURL := config.HomeURL
	if homeURL == "" {
		if b.mount != "" {
			homeURL = "/"
		} else {
			homeURL = b.base
		}
	}
	b.homeURL = homeURL
	b.noRootTOC = config.NoRootTOC
	b.extraCSS = append([]string(nil), config.ExtraCSS...)
	b.extraJS = append([]string(nil), config.ExtraJS...)
	b.lang = config.Lang
	b.brandLogo = config.BrandLogo
	b.templatesDir = config.TemplatesDir
	b.hideProgress = config.HideProgress
	if b.lang == "" {
		b.lang = defaultLang
	}
	b.version = config.Version
	b.WithChrome(config.NavLinks, config.FooterText)
	if config.Theme != nil {
		b.WithTheme(config.Theme)
	}
	pages, err := b.Pages()
	if err != nil {
		return nil, err
	}
	if err := exportPages(config.Output, pages, b.mount); err != nil {
		return nil, err
	}
	if len(config.ExtraCSS) == 0 {
		if err := exportMountedAssets(config.Output, b.mount, Assets()); err != nil {
			return nil, err
		}
	}
	searchIdx := b.BuildSearchIndex()
	navManifest := b.BuildNavManifest()
	if err := exportManifests(config.Output, b.mount, searchIdx, navManifest); err != nil {
		return nil, err
	}
	return b.createdPaths(config.Output), nil
}

func exportAssets(outDir string, assets map[string]string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	names := make([]string, 0, len(assets))
	for name := range assets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		out := filepath.Join(outDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, []byte(assets[name]), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// exportMountedAssets writes assets under outDir/mount when the book is
// mounted at a sub-path so links like /docs/assets/krewire.css resolve.
func exportMountedAssets(outDir, mount string, assets map[string]string) error {
	if mount == "" {
		return exportAssets(outDir, assets)
	}
	return exportAssets(filepath.Join(outDir, filepath.FromSlash(mount)), assets)
}

// WithChrome sets the book's navigation chrome: optional navbar links and
// footer text. Returns the Book for chaining.
func (b *Book) WithChrome(nav []Link, footer string) *Book {
	b.navLinks = append([]Link(nil), nav...)
	b.footerText = footer
	return b
}

// WithTheme enables the light/dark theme switcher. Returns the Book for
// chaining.
func (b *Book) WithTheme(t *Theme) *Book {
	if t != nil {
		b.theme = t
	}
	return b
}
