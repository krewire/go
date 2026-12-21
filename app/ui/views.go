package ui

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"strings"
	"sync"

	"pkg.krewire.com/go/ui/kiw"
)

// ViewEngine resolves and renders .kiw views by relative name from a root filesystem.
type ViewEngine struct {
	fsys fs.FS

	mu    sync.RWMutex
	cache map[string]*template.Template
}

// NewViewEngine returns a ViewEngine backed by the given root filesystem.
func NewViewEngine(fsys fs.FS) *ViewEngine {
	return &ViewEngine{
		fsys:  fsys,
		cache: make(map[string]*template.Template),
	}
}

// FS returns the underlying root filesystem.
func (e *ViewEngine) FS() fs.FS { return e.fsys }

// Render resolves name (appending .kiw when omitted) relative to the root
// filesystem, parses it, and executes it with data.
func (e *ViewEngine) Render(name string, data any) (string, error) {
	if e == nil || e.fsys == nil {
		return "", fmt.Errorf("view engine is not configured")
	}
	path := strings.TrimPrefix(strings.TrimSpace(name), "/")
	if path == "" {
		return "", fmt.Errorf("view name is required")
	}
	if !strings.HasSuffix(path, ".kiw") {
		path += ".kiw"
	}

	tmpl, err := e.load(path)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render view %q: %w", path, err)
	}
	return buf.String(), nil
}

func (e *ViewEngine) load(path string) (*template.Template, error) {
	e.mu.RLock()
	if tmpl, ok := e.cache[path]; ok {
		e.mu.RUnlock()
		return tmpl, nil
	}
	e.mu.RUnlock()

	raw, err := fs.ReadFile(e.fsys, path)
	if err != nil {
		return nil, fmt.Errorf("read view %q: %w", path, err)
	}
	mod, err := kiw.ParseKiw(string(raw))
	if err != nil {
		return nil, fmt.Errorf("parse view %q: %w", path, err)
	}
	tmpl, err := template.New(path).Parse(mod.Body)
	if err != nil {
		return nil, fmt.Errorf("compile view %q: %w", path, err)
	}

	e.mu.Lock()
	e.cache[path] = tmpl
	e.mu.Unlock()
	return tmpl, nil
}
