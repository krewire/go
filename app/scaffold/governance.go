package scaffold

import (
	"fmt"
	"strings"
)

func editorconfigTemplate() string {
	return `root = true

[*]
charset = utf-8
end_of_line = lf
insert_final_newline = true
trim_trailing_whitespace = true
indent_style = tab
indent_size = 4

[*.{yml,yaml,json,md,css,js,ts,kiw}]
indent_style = space
indent_size = 2
`
}

func gitattributesTemplate() string {
	return `* text=auto eol=lf
*.go text eol=lf
*.kiw text eol=lf
*.sh text eol=lf
*.png binary
*.jpg binary
*.webp binary
*.svg text eol=lf
`
}

func securityTemplate(name string) string {
	return fmt.Sprintf(`# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in **%s**, please report it privately to the maintainers instead of opening a public issue.
Include steps to reproduce, affected version, and potential impact.
`, name)
}

func changelogTemplate(name string) string {
	return fmt.Sprintf(`# Changelog

All notable changes to **%s** will be documented in this file.

## [Unreleased]

- Initial project scaffold following the Krewire directory structure standard.
`, name)
}

func krewireYamlTemplate(name, kind string) string {
	return fmt.Sprintf(`project:
  name: %s
  version: 0.1.0
  kind: %s

dev:
  port: 8080
`, name, kind)
}

func monorepoGitignoreTemplate() string {
	return `# Environment files
.env
.env.local
.env.*.local
!.env.example

# Krewire build outputs & caches
**/.krewire/
site/

# Unified runtime state
**/data/

# Python cache
__pycache__/
*.pyc

# Editor and OS noise
.idea/
.vscode/
*.swp
.DS_Store
`
}

func langCommonJSON(locale, name string) string {
	if locale == "id" {
		return fmt.Sprintf("{\n  \"app_name\": %q,\n  \"welcome\": \"Selamat datang di %s\"\n}\n", name, name)
	}
	return fmt.Sprintf("{\n  \"app_name\": %q,\n  \"welcome\": \"Welcome to %s\"\n}\n", name, name)
}

func appLoggingConfigTemplate() string {
	return `package config

// LoggingConfig configures structured application logging and error persistence.
type LoggingConfig struct {
	Dir    string ` + "`yaml:\"dir\"`" + `
	Level  string ` + "`yaml:\"level\"`" + `
	Format string ` + "`yaml:\"format\"`" + `
}

// DefaultLoggingConfig returns canonical runtime logging defaults under data/logs.
func DefaultLoggingConfig() LoggingConfig {
	return LoggingConfig{
		Dir:    "data/logs",
		Level:  "info",
		Format: "json",
	}
}
`
}

func appConfigTestTemplate() string {
	return `package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Dev.Port != 8080 {
		t.Errorf("Dev.Port = %d, want 8080", cfg.Dev.Port)
	}
	if cfg.Logging.Dir != "data/logs" {
		t.Errorf("Logging.Dir = %q, want data/logs", cfg.Logging.Dir)
	}
	if got := cfg.Addr(); got != ":8080" {
		t.Errorf("Addr() = %q, want :8080", got)
	}
}

func TestLoadAddrOverride(t *testing.T) {
	t.Setenv("APP_ADDR", ":9090")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := cfg.Addr(); got != ":9090" {
		t.Errorf("Addr() = %q, want :9090", got)
	}
}
`
}

func homeDomainFiles(module string) []file {
	prefix := "app/modules/home/"
	return []file{
		{
			name: prefix + "model.go",
			body: `// Package home implements the default domain vertical slice.
package home

// Greeting represents the home domain entity.
type Greeting struct {
	Name    string ` + "`json:\"name\"`" + `
	Message string ` + "`json:\"message\"`" + `
}
`,
		},
		{
			name: prefix + "store.go",
			body: `package home

// Store defines the persistence boundary for the home domain.
type Store interface {
	DefaultName() string
}

// MemoryStore is the default in-memory Store implementation.
type MemoryStore struct{}

// NewMemoryStore creates an in-memory Store.
func NewMemoryStore() *MemoryStore { return &MemoryStore{} }

// DefaultName returns the fallback greeting target name.
func (s *MemoryStore) DefaultName() string { return "world" }
`,
		},
		{
			name: prefix + "service.go",
			body: `package home

// Service holds home domain business logic.
type Service struct {
	store Store
}

// NewService constructs a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Greet builds a Greeting for name, falling back to the store default.
func (s *Service) Greet(name string) Greeting {
	if name == "" {
		name = s.store.DefaultName()
	}
	return Greeting{
		Name:    name,
		Message: "Hello, " + name,
	}
}
`,
		},
		{
			name: prefix + "handler.go",
			body: `package home

import (
	"net/http"

	rvweb "pkg.krewire.com/go/web/server"
	validation "pkg.krewire.com/go/security/validation"
)

// Handler serves HTTP endpoints for the home domain.
type Handler struct {
	svc *Service
}

// NewHandler creates a Handler wired to svc.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Status reports service health.
func (h *Handler) Status(w http.ResponseWriter, _ *http.Request, _ rvweb.Params) {
	rvweb.JSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": "0.1.0",
	})
}

// Greet returns a JSON greeting for the optional name query parameter.
func (h *Handler) Greet(w http.ResponseWriter, r *http.Request, _ rvweb.Params) {
	rvweb.JSON(w, http.StatusOK, h.svc.Greet(r.URL.Query().Get("name")))
}

// Contact validates a contact request payload.
func (h *Handler) Contact(w http.ResponseWriter, r *http.Request, _ rvweb.Params) {
	type contactReq struct {
		Email string ` + "`json:\"email\" validate:\"required,email\"`" + `
		Name  string ` + "`json:\"name\" validate:\"required,len=3\"`" + `
	}
	var req contactReq
	if err := rvweb.ReadJSON(r, &req); err != nil {
		rvweb.Error(w, err)
		return
	}
	if err := validation.Struct(&req); err != nil {
		rvweb.Error(w, &rvweb.HTTPError{Status: http.StatusBadRequest, Code: "invalid", Message: err.Error()})
		return
	}
	rvweb.JSON(w, http.StatusCreated, map[string]string{"email": req.Email})
}
`,
		},
		{
			name: prefix + "module.go",
			body: `package home

import (
	rvapp "pkg.krewire.com/go/app/kernel"
	rvweb "pkg.krewire.com/go/web/server"
)

// Module wires the home domain slice into the application container and router.
type Module struct{}

// Register binds Store, Service, and Handler singletons.
func (m *Module) Register(c *rvapp.Container) error {
	if err := rvapp.Singleton[Store](c, func() Store { return NewMemoryStore() }); err != nil {
		return err
	}
	if err := rvapp.Singleton[*Service](c, func() *Service {
		s, _ := rvapp.Resolve[Store](c)
		return NewService(s)
	}); err != nil {
		return err
	}
	return rvapp.Singleton[*Handler](c, func() *Handler {
		svc, _ := rvapp.Resolve[*Service](c)
		return NewHandler(svc)
	})
}

// Boot mounts the home domain routes onto the resolved *web.App.
func (m *Module) Boot(c *rvapp.Container) error {
	a, err := rvapp.Resolve[*rvweb.App](c)
	if err != nil {
		return err
	}
	h, err := rvapp.Resolve[*Handler](c)
	if err != nil {
		return err
	}
	a.Router().Get("/api/status", h.Status)
	a.Router().Get("/api/greet", h.Greet)
	a.Router().Post("/api/contact", h.Contact)
	return nil
}
`,
		},
		{
			name: prefix + "home_test.go",
			body: `package home

import "testing"

func TestServiceGreet(t *testing.T) {
	svc := NewService(NewMemoryStore())
	if got := svc.Greet(""); got.Name != "world" || got.Message != "Hello, world" {
		t.Fatalf("Greet(\"\") = %+v, want world greeting", got)
	}
	if got := svc.Greet("Krewire"); got.Name != "Krewire" || got.Message != "Hello, Krewire" {
		t.Fatalf("Greet(\"Krewire\") = %+v, want Krewire greeting", got)
	}
}
`,
		},
	}
}

func appSlug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, "_", "-")
	if s == "" || s == "." || s == "/" {
		return "app"
	}
	return s
}
