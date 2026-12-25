package scaffold

import "fmt"

func internalAppTemplate(module string) string {
	return fmt.Sprintf(`// Package providers composes the application container and returns the ready *web.App.
package providers

import (
	"io/fs"

	rvapp "pkg.krewire.com/go/app/kernel"
	rvweb "pkg.krewire.com/go/web/server"
	"%s"
	"%s"
	"%s"
	"%s"
	"%s"
	"%s"
	"%s"
)

// AppConfig wraps the typed application configuration bound in the container.
type AppConfig struct {
	Meta *config.Config
}

type webProvider struct{}

func (p *webProvider) Register(c *rvapp.Container) error {
	return rvapp.Singleton[*rvweb.App](c, func() *rvweb.App { return rvweb.NewApp() })
}

func (p *webProvider) Boot(c *rvapp.Container) error {
	a, err := rvapp.Resolve[*rvweb.App](c)
	if err != nil {
		return err
	}
	a.Theme(theme.New())
	a.Layout(layouts.Shell())
	a.Component(components.Hero())

	sub, err := fs.Sub(public.Files, "assets")
	if err != nil {
		return err
	}
	a.Static("/assets", sub)
	pages.Register(a)
	return nil
}

// NewApp assembles the full application and returns the ready *web.App.
func NewApp(cfg *config.Config) (*rvweb.App, error) {
	container, err := rvapp.NewApp(
		&configProvider{cfg: cfg},
		&webProvider{},
		&home.Module{},
		&AppProvider{},
	).Build()
	if err != nil {
		return nil, err
	}
	return rvapp.Resolve[*rvweb.App](container)
}

type configProvider struct {
	cfg *config.Config
}

func (p *configProvider) Register(c *rvapp.Container) error {
	return rvapp.Singleton[*AppConfig](c, func() *AppConfig {
		return &AppConfig{Meta: p.cfg}
	})
}

func (p *configProvider) Boot(_ *rvapp.Container) error { return nil }
`, module+"/app/config", module+"/app/modules/home", module+"/public", module+"/views/layouts", module+"/views/pages", module+"/views/theme", module+"/views/components")
}

func internalAppProviderTemplate(module string) string {
	return fmt.Sprintf(`// Package providers houses application-level service and route providers.
package providers

import (
	rvapp "pkg.krewire.com/go/app/kernel"
	rvweb "pkg.krewire.com/go/web/server"
	"%s"
)

// AppProvider registers application bindings and modular route groups (web, api, mcp).
type AppProvider struct{}

// Register binds application services before Boot runs.
func (p *AppProvider) Register(_ *rvapp.Container) error {
	return nil
}

// Boot mounts modular routes onto the resolved *web.App.
func (p *AppProvider) Boot(c *rvapp.Container) error {
	a, err := rvapp.Resolve[*rvweb.App](c)
	if err != nil {
		return err
	}
	routes.RegisterWeb(a)
	routes.RegisterAPI(a)
	routes.RegisterMCP(a)
	return nil
}
`, module+"/routes")
}

func routesWebTemplate() string {
	return `// Package routes organizes HTTP endpoints by domain (web, api, mcp).
package routes

import (
	"net/http"

	rvweb "pkg.krewire.com/go/web/server"
)

// RegisterWeb mounts browser-facing SSR and static web routes.
func RegisterWeb(a *rvweb.App) {
	a.Get("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	})
}
`
}

func routesAPITemplate() string {
	return `package routes

import (
	"net/http"

	rvweb "pkg.krewire.com/go/web/server"
)

// RegisterAPI mounts JSON API routes.
func RegisterAPI(a *rvweb.App) {
	a.Get("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{\"status\":\"ok\"}"))
	})
}
`
}

func routesMCPTemplate() string {
	return `package routes

import (
	"net/http"

	rvweb "pkg.krewire.com/go/web/server"
)

// RegisterMCP mounts Model Context Protocol endpoints.
func RegisterMCP(a *rvweb.App) {
	a.Get("/mcp/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{\"protocol\":\"mcp\",\"status\":\"ready\"}"))
	})
}
`
}

func internalConfigTemplate() string {
	return `// Package config defines typed application configuration
// using struct defaults, optional YAML files, and environment overrides.
package config

import (
	"fmt"
	"os"

	rconfig "pkg.krewire.com/go/config"
	validation "pkg.krewire.com/go/security/validation"
)

// Config holds the typed application configuration sections.
type Config struct {
	Project Project       ` + "`yaml:\"project\"`" + `
	Dev     Dev           ` + "`yaml:\"dev\"`" + `
	Logging LoggingConfig ` + "`yaml:\"logging\"`" + `
}

// Project holds the project metadata section.
type Project struct {
	Name    string ` + "`yaml:\"name\" validate:\"required\"`" + `
	Version string ` + "`yaml:\"version\"`" + `
}

// Dev holds the HTTP server development settings.
type Dev struct {
	Port int ` + "`yaml:\"port\"`" + `
}

// Addr returns the listen address derived from APP_ADDR or dev.port.
func (c *Config) Addr() string {
	if addr := os.Getenv("APP_ADDR"); addr != "" {
		return addr
	}
	if c.Dev.Port > 0 {
		return fmt.Sprintf(":%d", c.Dev.Port)
	}
	return ":8080"
}

// Env returns the environment variable for key, or fallback if unset or empty.
func Env(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

// Load returns zero-config defaults overlaid with environment variables and validated.
func Load() (*Config, error) {
	cfg := &Config{
		Project: Project{Name: "app", Version: "0.1.0"},
		Dev:     Dev{Port: 8080},
		Logging: DefaultLoggingConfig(),
	}
	if err := rconfig.Override(cfg, os.LookupEnv); err != nil {
		return nil, err
	}
	if err := validation.Struct(cfg); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}
`
}
