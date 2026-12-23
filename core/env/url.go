package env

import (
	"os"
	"strings"
)

// URLResolver resolves service URLs following Krewire's precedence order:
//  1. .env / process environment (<SERVICE>_URL, APP_URL for web/home)
//  2. krewire.yaml overrides (YAML)
//  3. Application config overrides (Config)
//  4. Application container defaults (Container) or built-in environment defaults
type URLResolver struct {
	// TargetEnv selects built-in defaults (e.g. "staging", "production").
	// When empty, APP_ENV from EnvLookup is used.
	TargetEnv string

	// EnvLookup reads environment variables; defaults to os.Getenv.
	EnvLookup func(string) string

	// YAML holds base URLs loaded from krewire.yaml keyed by service name.
	YAML map[string]string

	// Config holds base URLs loaded from application config keyed by service name.
	Config map[string]string

	// Container holds base URLs provided by the container runtime keyed by service name.
	Container map[string]string
}

// ServiceURL resolves a service URL using process environment variables first,
// then built-in defaults for APP_ENV.
func ServiceURL(service string, parts ...string) string {
	return (URLResolver{}).ServiceURL(service, parts...)
}

// ServiceURL resolves the base URL for service using the precedence:
// .env -> krewire.yaml -> app config -> app container -> built-in default,
// then appends any path segments.
func (r URLResolver) ServiceURL(service string, parts ...string) string {
	key := normalizeServiceKey(service)
	base := r.resolveBase(key)
	if base == "" {
		return ""
	}
	base = strings.TrimRight(base, "/")
	for _, p := range parts {
		trimmed := strings.Trim(p, "/")
		if trimmed == "" {
			continue
		}
		base += "/" + trimmed
	}
	return base
}

func (r URLResolver) lookupEnv(name string) string {
	if r.EnvLookup != nil {
		return strings.TrimSpace(r.EnvLookup(name))
	}
	return strings.TrimSpace(os.Getenv(name))
}

func (r URLResolver) resolveBase(key string) string {
	// 1. .env / process environment
	if v := r.lookupEnv(strings.ToUpper(key) + "_URL"); v != "" {
		return v
	}
	if key == "web" {
		if v := r.lookupEnv("APP_URL"); v != "" {
			return v
		}
	}

	// 2. krewire.yaml
	if v := lookupMap(r.YAML, key); v != "" {
		return v
	}

	// 3. app config
	if v := lookupMap(r.Config, key); v != "" {
		return v
	}

	// 4. app container
	if v := lookupMap(r.Container, key); v != "" {
		return v
	}

	// Built-in environment fallback
	target := strings.ToLower(strings.TrimSpace(r.TargetEnv))
	if target == "" {
		target = strings.ToLower(r.lookupEnv("APP_ENV"))
	}
	return DefaultServiceBase(target, key)
}

func lookupMap(m map[string]string, key string) string {
	if len(m) == 0 {
		return ""
	}
	if v := strings.TrimSpace(m[key]); v != "" {
		return v
	}
	if key == "web" {
		if v := strings.TrimSpace(m["home"]); v != "" {
			return v
		}
	}
	return ""
}

func normalizeServiceKey(service string) string {
	k := strings.ToLower(strings.TrimSpace(service))
	if k == "home" || k == "site" {
		return "web"
	}
	return k
}

// DefaultServiceBase returns the canonical base URL for a Krewire service
// in the given environment ("staging" or production fallback).
func DefaultServiceBase(targetEnv, service string) string {
	key := normalizeServiceKey(service)
	if strings.EqualFold(strings.TrimSpace(targetEnv), "staging") {
		switch key {
		case "web":
			return "https://staging.krewire.com"
		case "docs", "auth", "cloud", "dash", "course", "pkg", "open":
			return "https://staging.krewire.com/" + key
		default:
			return ""
		}
	}

	switch key {
	case "web":
		return "https://krewire.com"
	case "docs", "auth", "cloud", "dash", "course", "pkg", "open":
		return "https://" + key + ".krewire.com"
	default:
		return ""
	}
}
