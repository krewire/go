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
	Name              string
	Environment       string
	Addr              string
	HealthPath        string
	ReadyPath         string
	MetricsPath       string
	Debug             bool
	LogDir            string
	LogLevel          string
	LogFormat         string
	DisableErrorFiles bool
	ShutdownTimeout   time.Duration
	CORSOrigins       []string
	// DisableCSRF disables the default CSRF middleware for API-only applications.
	DisableCSRF bool
	// TrustedProxies lists proxy CIDR ranges allowed to supply X-Forwarded-* headers.
	TrustedProxies []string
	// EnableTrimStrings enables whitespace trimming on query and URL-encoded form inputs.
	EnableTrimStrings bool
	// EnableMethodOverride enables _method / X-HTTP-Method-Override on POST requests.
	EnableMethodOverride bool
	DatabaseURL          string
}

// Normalize fills production-safe defaults on Config.
func (c Config) Normalize() Config {
	if c.Name == "" {
		c.Name = "krewire-app"
	}
	if c.Environment == "" {
		if e := strings.TrimSpace(os.Getenv("KREWIRE_ENV")); e != "" {
			c.Environment = e
		} else if e := strings.TrimSpace(os.Getenv("APP_ENV")); e != "" {
			c.Environment = e
		} else {
			c.Environment = "development"
		}
	}
	if !c.Debug {
		if v, ok := parseEnvBool("APP_DEBUG"); ok {
			c.Debug = v
		}
	}
	if c.Addr == "" {
		if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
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
	if len(c.TrustedProxies) == 0 {
		c.TrustedProxies = TrustedProxiesFromEnv()
	}
	if strings.TrimSpace(c.LogDir) == "" {
		if d := strings.TrimSpace(os.Getenv("KREWIRE_LOG_DIR")); d != "" {
			c.LogDir = d
		} else {
			c.LogDir = "data/logs"
		}
	}
	if strings.TrimSpace(c.LogLevel) == "" {
		if l := strings.TrimSpace(os.Getenv("LOG_LEVEL")); l != "" {
			c.LogLevel = strings.ToLower(l)
		} else if c.Debug {
			c.LogLevel = "debug"
		} else {
			c.LogLevel = "info"
		}
	} else {
		c.LogLevel = strings.ToLower(strings.TrimSpace(c.LogLevel))
	}
	if strings.TrimSpace(c.LogFormat) == "" {
		if f := strings.TrimSpace(os.Getenv("LOG_FORMAT")); f != "" {
			c.LogFormat = strings.ToLower(f)
		} else if c.ParsedEnv() == env.EnvProduction {
			c.LogFormat = "json"
		} else {
			c.LogFormat = "text"
		}
	} else {
		c.LogFormat = strings.ToLower(strings.TrimSpace(c.LogFormat))
	}
	if c.ShutdownTimeout <= 0 {
		c.ShutdownTimeout = 10 * time.Second
	}
	if c.DatabaseURL == "" {
		c.DatabaseURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	return c
}

// PersistErrorFiles reports whether 5xx and panic records should be written to
// data/logs/krewire_<timestamp>_<log_id>.log.
func (c Config) PersistErrorFiles() bool {
	if c.DisableErrorFiles {
		return false
	}
	return c.ParsedEnv() != env.EnvTesting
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

// TrustedProxiesFromEnv parses TRUSTED_PROXY_CIDRS (comma-separated CIDRs/IPs).
// When unset, it defaults to loopback and private RFC1918 proxy networks.
func TrustedProxiesFromEnv() []string {
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if raw == "" {
		return []string{
			"127.0.0.1/32",
			"::1/128",
			"10.0.0.0/8",
			"172.16.0.0/12",
			"192.168.0.0/16",
		}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseEnvBool(key string) (bool, bool) {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}
