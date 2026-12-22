// Package config composes pkg.krewire.com/go/core/env into typed runtime
// configuration for Krewire applications.
package config

import (
	"os"
	"strings"
	"time"

	"pkg.krewire.com/go/core/env"
)

// Config configures a Krewire application.
type Config struct {
	Name            string
	Environment     string
	Addr            string
	HealthPath      string
	ReadyPath       string
	MetricsPath     string
	Debug           bool
	ShutdownTimeout time.Duration
	CORSOrigins     []string
	// DisableCSRF disables the default CSRF middleware for API-only applications.
	DisableCSRF bool
	DatabaseURL string
}

// Normalize fills production-safe defaults on Config.
func (c Config) Normalize() Config {
	if c.Name == "" {
		c.Name = "krewire-app"
	}
	if c.Environment == "" {
		if e := os.Getenv("KREWIRE_ENV"); e != "" {
			c.Environment = e
		} else {
			c.Environment = "development"
		}
	}
	if c.Addr == "" {
		if port := os.Getenv("PORT"); port != "" {
			if strings.HasPrefix(port, ":") {
				c.Addr = port
			} else {
				c.Addr = ":" + port
			}
		} else {
			c.Addr = ":8080"
		}
	}
	if c.HealthPath == "" {
		c.HealthPath = "/healthz"
	}
	if c.ReadyPath == "" {
		c.ReadyPath = "/readyz"
	}
	if c.MetricsPath == "" {
		c.MetricsPath = "/metrics"
	}
	if c.ShutdownTimeout <= 0 {
		c.ShutdownTimeout = 10 * time.Second
	}
	if c.DatabaseURL == "" {
		c.DatabaseURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	return c
}

// ParsedEnv returns the validated pkg.krewire.com/go/core/env environment value.
func (c Config) ParsedEnv() env.Env {
	parsed, err := env.ParseEnv(c.Environment)
	if err != nil {
		return env.Env(c.Environment)
	}
	return parsed
}

// Get returns an environment variable with fallback.
func Get(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
