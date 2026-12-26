package ts

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	dataAttrRe         = regexp.MustCompile(`data-([a-z0-9-]+)`)
	directiveAttrRe    = regexp.MustCompile(`\b([a-z0-9]+-(?:data|show|text|html|model|if|for|init|effect|ref|cloak|on|bind|toggle|dismiss|copy|tabs|tab|modal|drawer|dropdown|collapse|theme-toggle|reveal|transition|enter|leave))\b`)
	bareReactiveAttrRe = regexp.MustCompile(`\s(data|show|text|html|model|init|effect|ref|enter|leave|reveal|onscroll|transition|delay|duration|threshold)(?:\.[a-z]+)?\s*=`)
	bareReactiveFlagRe = regexp.MustCompile(`\s(cloak|transition|reveal|onscroll)(?:\s|>)`)
	bareOnBindAttrRe   = regexp.MustCompile(`\s(on|bind|animate):[a-z0-9.-]+\s*=`)
	shorthandOnRe      = regexp.MustCompile(`\s@[a-z0-9.-]+`)
	shorthandBindRe    = regexp.MustCompile(`\s:[a-z0-9-]+=`)
	classToken         = regexp.MustCompile(`(?:class|className)\s*=\s*["']([^"']+)["']`)
)

// ScanSource extracts interactive behavior tokens, reactive directives, and
// data-* triggers from HTML, .kiw, template, Markdown, Go, or JS source code.
func ScanSource(src string) []string {
	seen := make(map[string]bool)
	for _, m := range dataAttrRe.FindAllStringSubmatch(src, -1) {
		if len(m) > 1 {
			seen[m[1]] = true
		}
	}
	for _, m := range directiveAttrRe.FindAllStringSubmatch(src, -1) {
		if len(m) > 1 {
			seen[m[1]] = true
		}
	}
	for _, m := range bareReactiveAttrRe.FindAllStringSubmatch(src, -1) {
		if len(m) > 1 {
			seen[m[1]] = true
		}
	}
	for _, m := range bareReactiveFlagRe.FindAllStringSubmatch(src, -1) {
		if len(m) > 1 {
			seen[m[1]] = true
		}
	}
	for _, m := range bareOnBindAttrRe.FindAllStringSubmatch(src, -1) {
		if len(m) > 1 {
			seen[m[1]] = true
		}
	}
	if strings.Contains(src, "animate:enter") || strings.Contains(src, "animate:leave") || strings.Contains(src, "animate:duration") {
		seen["transition"] = true
	}
	if strings.Contains(src, "animate:onscroll") || strings.Contains(src, "animate:reveal") {
		seen["reveal"] = true
	}
	if shorthandOnRe.MatchString(src) {
		seen["@"] = true
	}
	if shorthandBindRe.MatchString(src) {
		seen[":"] = true
	}
	for _, m := range classToken.FindAllStringSubmatch(src, -1) {
		if len(m) > 1 {
			for _, cls := range strings.Fields(m[1]) {
				seen[cls] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for tok := range seen {
		out = append(out, tok)
	}
	return out
}

// ScanDir walks root and extracts behavior and directive tokens across all
// template, markup, component, and script files.
func ScanDir(root string) ([]string, error) {
	seen := make(map[string]bool)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".html", ".kiw", ".tmpl", ".gohtml", ".md", ".go", ".js", ".jsx", ".tsx", ".vue", ".svelte":
		default:
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		for _, tok := range ScanSource(string(data)) {
			seen[tok] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for tok := range seen {
		out = append(out, tok)
	}
	return out, nil
}
