// Package config composes pkg.krewire.com/go/core/env into typed runtime
// configuration for Krewire applications.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"

	cfgload "pkg.krewire.com/go/config"
	"pkg.krewire.com/go/core/env"
)

// Config configures a Krewire application following 12-Factor precedence:
// struct defaults < YAML configuration file < environment variables.
type Config struct {
	Name              string        `yaml:"name" env:"APP_NAME"`
	Target            string        `yaml:"target" env:"APP_TARGET"`
	Environment       string        `yaml:"environment" env:"APP_ENV"`
	Addr              string        `yaml:"addr" env:"APP_ADDR"`
	HealthPath        string        `yaml:"health_path" env:"HEALTH_PATH"`
	ReadyPath         string        `yaml:"ready_path" env:"READY_PATH"`
	MetricsPath       string        `yaml:"metrics_path" env:"METRICS_PATH"`
	Debug             bool          `yaml:"debug" env:"APP_DEBUG"`
	LogDir            string        `yaml:"log_dir" env:"KREWIRE_LOG_DIR"`
	LogLevel          string        `yaml:"log_level" env:"LOG_LEVEL"`
	LogFormat         string        `yaml:"log_format" env:"LOG_FORMAT"`
	DisableErrorFiles bool          `yaml:"disable_error_files" env:"DISABLE_ERROR_FILES"`
	ShutdownTimeout   time.Duration `yaml:"shutdown_timeout" env:"SHUTDOWN_TIMEOUT"`
	CORSOrigins       []string      `yaml:"cors_origins"`
	// DisableCSRF disables the default CSRF middleware for API-only applications.
	DisableCSRF bool `yaml:"disable_csrf" env:"DISABLE_CSRF"`
	// TrustedProxies lists proxy CIDR ranges allowed to supply X-Forwarded-* headers.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// EnableTrimStrings enables whitespace trimming on query and URL-encoded form inputs.
	EnableTrimStrings bool `yaml:"enable_trim_strings" env:"ENABLE_TRIM_STRINGS"`
	// EnableMethodOverride enables _method / X-HTTP-Method-Override on POST requests.
	EnableMethodOverride bool          `yaml:"enable_method_override" env:"ENABLE_METHOD_OVERRIDE"`
	DatabaseURL          string        `yaml:"database_url" env:"DATABASE_URL"`
	SSREndpoint          string        `yaml:"ssr_endpoint" env:"SSR_ENDPOINT"`
	SSREngines           []string      `yaml:"ssr_engines"`
	SSRTimeout           time.Duration `yaml:"ssr_timeout" env:"SSR_TIMEOUT"`
}

// Load reads a YAML configuration file (if present), applies environment
// overrides via pkg.krewire.com/go/config, and normalizes defaults.
func Load(path string) (Config, error) {
	return LoadWithEnv(path, os.LookupEnv)
}

// LoadWithEnv loads configuration from path using a custom environment lookup
// function, enforcing: struct defaults < YAML file < environment variables.
func LoadWithEnv(path string, lookup func(string) (string, bool)) (Config, error) {
	var cfg Config
	if strings.TrimSpace(path) != "" {
		if err := cfgload.LoadOrDefault(path, &cfg); err != nil {
			return cfg, err
		}
	}
	if lookup != nil {
		if err := cfgload.Override(&cfg, lookup); err != nil {
			return cfg, err
		}
	}
	return cfg.Normalize(), nil
}

// ProjectEnv returns the canonical environment variable representation of this
// normalized configuration for controlled propagation to child processes or plugins.
func (c Config) ProjectEnv() map[string]string {
	norm := c.Normalize()
	out := map[string]string{
		"APP_NAME":        norm.Name,
		"APP_TARGET":      norm.Target,
		"APP_ENV":         norm.Environment,
		"APP_ADDR":        norm.Addr,
		"APP_DEBUG":       strconv.FormatBool(norm.Debug),
		"KREWIRE_LOG_DIR": norm.LogDir,
		"LOG_LEVEL":       norm.LogLevel,
		"LOG_FORMAT":      norm.LogFormat,
	}
	if norm.DatabaseURL != "" {
		out["DATABASE_URL"] = norm.DatabaseURL
	}
	if norm.SSREndpoint != "" {
		out["SSR_ENDPOINT"] = norm.SSREndpoint
	}
	if len(norm.SSREngines) > 0 {
		out["SSR_ENGINES"] = strings.Join(norm.SSREngines, ",")
	}
	return out
}

// ApplyEnv projects normalized configuration keys into the process environment
// when those keys are currently unset, preserving explicit operator overrides.
func (c Config) ApplyEnv() error {
	for k, v := range c.ProjectEnv() {
		if _, exists := os.LookupEnv(k); !exists {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// Normalize fills production-safe defaults on Config.
func (c Config) Normalize() Config {
	if c.Name == "" {
		c.Name = "krewire-app"
	}
	c.Target = strings.ToLower(strings.TrimSpace(c.Target))
	if c.Target == "" {
		if t := strings.TrimSpace(os.Getenv("APP_TARGET")); t != "" {
			c.Target = strings.ToLower(t)
		} else {
			c.Target = "web"
		}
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
	c.SSREndpoint = strings.TrimSpace(c.SSREndpoint)
	if c.SSREndpoint == "" {
		c.SSREndpoint = strings.TrimSpace(os.Getenv("SSR_ENDPOINT"))
	}
	if len(c.SSREngines) == 0 {
		c.SSREngines = SSREnginesFromEnv()
	}
	if c.SSRTimeout <= 0 {
		c.SSRTimeout = 5 * time.Second
	}
	return c
}

// SSREnginesFromEnv parses SSR_ENGINES (comma-separated engine names).
func SSREnginesFromEnv() []string {
	raw := strings.TrimSpace(os.Getenv("SSR_ENGINES"))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.ToLower(strings.TrimSpace(p)); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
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
