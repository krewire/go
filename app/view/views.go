package view

import (
	"fmt"
	"html"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/krewire/ui/kiw"
	"github.com/krewire/ui/web/components"
	"pkg.krewire.com/go/web/server/ssg"
)

var postFormTagRe = regexp.MustCompile(`(?is)<form\b[^>]*method\s*=\s*["']?post["']?[^>]*>`)

// InjectCSRF inserts a hidden csrf_token input right after each POST <form>
// opening tag in html when token is non-empty and the form does not already
// include a csrf_token field.
func InjectCSRF(markup, token string) string {
	token = strings.TrimSpace(token)
	if token == "" || !strings.Contains(strings.ToLower(markup), "<form") {
		return markup
	}
	field := `<input type="hidden" name="csrf_token" value="` + html.EscapeString(token) + `">`
	var out strings.Builder
	last := 0
	matches := postFormTagRe.FindAllStringIndex(markup, -1)
	for _, m := range matches {
		out.WriteString(markup[last:m[1]])
		// Check only within this form element up to its closing </form>.
		rest := markup[m[1]:]
		end := strings.Index(strings.ToLower(rest), "</form>")
		body := rest
		if end >= 0 {
			body = rest[:end]
		}
		if !strings.Contains(body, `name="csrf_token"`) && !strings.Contains(body, `name='csrf_token'`) {
			out.WriteString(field)
		}
		last = m[1]
	}
	out.WriteString(markup[last:])
	return out.String()
}

// ViewEngine resolves and renders .kiw views by relative name from a root
// filesystem with the built-in Krewire UI component catalog pre-registered.
type ViewEngine struct {
	fsys fs.FS

	mu   sync.Mutex
	site *ssg.Site
}

// NewViewEngine returns a ViewEngine backed by the given root filesystem.
func NewViewEngine(fsys fs.FS) *ViewEngine {
	return &ViewEngine{fsys: fsys}
}

// FS returns the underlying root filesystem.
func (e *ViewEngine) FS() fs.FS { return e.fsys }

// Render resolves name (appending .kiw when omitted) relative to the root
// filesystem and renders it with data using the Krewire UI component catalog.
func (e *ViewEngine) Render(name string, data any) (string, error) {
	if e == nil || e.fsys == nil {
		return "", fmt.Errorf("view engine is not configured")
	}
	rel := strings.TrimPrefix(strings.TrimSpace(name), "/")
	if rel == "" {
		return "", fmt.Errorf("view name is required")
	}
	rel = strings.TrimSuffix(rel, ".kiw")

	site, err := e.getSite()
	if err != nil {
		return "", err
	}
	page := &ssg.Page{
		Path:   "/" + rel,
		Layout: "__raw",
		Root:   viewComponentName(rel),
		Data:   data,
	}
	html, err := site.RenderPage(page)
	if err != nil {
		return "", fmt.Errorf("render view %q: %w", rel+".kiw", err)
	}
	return html, nil
}

func (e *ViewEngine) getSite() (*ssg.Site, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.site != nil {
		return e.site, nil
	}
	s := ssg.New()
	s.Layout(ssg.Layout{Name: "__raw", Body: "{{.Content}}"})
	if err := loadComponentFS(s, components.FS, ""); err != nil {
		return nil, err
	}
	if err := loadComponentFS(s, e.fsys, "__view_"); err != nil {
		return nil, err
	}
	e.site = s
	return s, nil
}

func viewComponentName(rel string) string {
	return "__view_" + strings.ReplaceAll(filepath.ToSlash(rel), "/", "_")
}

func loadComponentFS(s *ssg.Site, fsys fs.FS, prefix string) error {
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".kiw") {
			return err
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		mod, err := kiw.ParseKiw(string(raw))
		if err != nil {
			return fmt.Errorf("parse view %q: %w", p, err)
		}
		rel := strings.TrimSuffix(filepath.ToSlash(p), ".kiw")
		name := rel
		if prefix != "" {
			name = viewComponentName(rel)
		}
		s.Component(ssg.Component{
			Name:  name,
			Body:  mod.Body,
			Style: strings.Join(mod.Styles, "\n"),
		})
		return nil
	})
}
