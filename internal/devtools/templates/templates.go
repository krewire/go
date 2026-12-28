// Package templates holds the project starters of Krewire and renders them
// into a directory. It is the single source of a starter: krew, the
// conformance fixtures and the documentation all read it from here.
//
// A file named *.tmpl is rendered with text/template using the delimiters
// <% and %> (so html/template actions in a starter survive) and written
// without the suffix; gitignore and env.example become dotfiles. Every other
// file is copied verbatim.
package templates

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
)

// FS holds the embedded starters, one directory each under "new".
//
//go:embed all:new
var FS embed.FS

// Store is the starter name of the online store.
const Store = "store"

// Data parameterises a starter.
type Data struct {
	// Name is the project name: a lower-case slug.
	Name string
	// Module is the Go module path; it defaults to Name.
	Module string
}

var (
	nameRe   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,38}$`)
	moduleRe = regexp.MustCompile(`^[a-z0-9][A-Za-z0-9._~/-]{0,199}$`)
	dotfiles = map[string]string{"gitignore": ".gitignore", "env.example": ".env.example"}
)

// ErrNotEmpty is returned when the target directory already has content.
var ErrNotEmpty = errors.New("templates: target directory is not empty")

// Names lists the embedded starters.
func Names() []string {
	entries, _ := fs.ReadDir(FS, "new")
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// New renders the embedded starter name into dir, which must be missing or
// empty, and returns the created paths relative to dir, sorted.
func New(name, dir string, d Data) ([]string, error) {
	sub, err := fs.Sub(FS, path.Join("new", name))
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(sub, "."); err != nil {
		return nil, fmt.Errorf("templates: unknown starter %q (have %s)", name, strings.Join(Names(), ", "))
	}
	return Render(sub, dir, d)
}

// Render renders the starter in src (for example a checkout of another
// commit) into dir. See New.
func Render(src fs.FS, dir string, d Data) ([]string, error) {
	if d.Module == "" {
		d.Module = d.Name
	}
	if !nameRe.MatchString(d.Name) {
		return nil, fmt.Errorf("templates: name %q must be a lower-case slug", d.Name)
	}
	if !moduleRe.MatchString(d.Module) || strings.Contains(d.Module, "..") {
		return nil, fmt.Errorf("templates: invalid module path %q", d.Module)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotEmpty, dir)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var created []string
	err := fs.WalkDir(src, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		body, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		out := p
		if trimmed, ok := strings.CutSuffix(p, ".tmpl"); ok {
			out = trimmed
			if body, err = execute(p, body, d); err != nil {
				return err
			}
		}
		if dot, ok := dotfiles[path.Base(out)]; ok {
			out = path.Join(path.Dir(out), dot)
		}
		dst := filepath.Join(dir, filepath.FromSlash(out))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		created = append(created, out)
		return os.WriteFile(dst, body, 0o644)
	})
	sort.Strings(created)
	return created, err
}

func execute(name string, body []byte, d Data) ([]byte, error) {
	t, err := template.New(name).Delims("<%", "%>").Option("missingkey=error").Parse(string(body))
	if err != nil {
		return nil, fmt.Errorf("templates: %w", err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, d); err != nil {
		return nil, fmt.Errorf("templates: %w", err)
	}
	return buf.Bytes(), nil
}
