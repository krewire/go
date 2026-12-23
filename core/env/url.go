package env

import (
	"os"
	"strings"
)

// URLResolver resolves runtime service URLs following Krewire's precedence order:
//  1. .env / process environment (<SERVICE>_URL, APP_URL for web/home)
//  2. Application config overrides (Config)
//  3. Application container defaults (Container)
//  4. Built-in defaults for TargetEnv / APP_ENV
type URLResolver struct {
	// TargetEnv selects built-in defaults (e.g. "staging", "production").
	// When empty, APP_ENV from EnvLookup is used.
	TargetEnv string

	// EnvLookup reads environment variables; defaults to os.Getenv.
	EnvLookup func(string) string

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

// AssetURL resolves a static asset URL using ASSET_URL (or ASSETS_URL) first,
// then built-in defaults for APP_ENV.
func AssetURL(parts ...string) string {
	return (URLResolver{}).AssetURL(parts...)
}

// StorageURL resolves a storage/media URL using STORAGE_URL first,
// then built-in defaults for APP_ENV.
func StorageURL(parts ...string) string {
	return (URLResolver{}).StorageURL(parts...)
}

// AssetURL resolves a static asset URL using the URLResolver precedence order.
func (r URLResolver) AssetURL(parts ...string) string {
	return r.ServiceURL("asset", parts...)
}

// StorageURL resolves a storage/media URL using the URLResolver precedence order.
func (r URLResolver) StorageURL(parts ...string) string {
	return r.ServiceURL("storage", parts...)
}

// ServiceURL resolves the base URL for service using the precedence:
// .env -> app config -> app container -> built-in default,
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
	if key == "asset" {
		if v := r.lookupEnv("ASSETS_URL"); v != "" {
			return v
		}
	}

	// 2. app config
	if v := lookupMap(r.Config, key); v != "" {
		return v
	}

	// 3. app container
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
	switch k {
	case "home", "site":
		return "web"
	case "assets":
		return "asset"
	default:
		return k
	}
}

// DefaultServiceBase returns the canonical base URL for a Krewire service
// in the given environment ("staging" or production fallback).
func DefaultServiceBase(targetEnv, service string) string {
	key := normalizeServiceKey(service)
	if strings.EqualFold(strings.TrimSpace(targetEnv), "staging") {
		switch key {
		case "web":
			return "https://staging.krewire.com"
		case "asset":
			return "https://staging.krewire.com/assets"
		case "storage":
			return "https://staging.krewire.com/storage"
		case "docs", "auth", "cloud", "dash", "course", "pkg", "open":
			return "https://staging.krewire.com/" + key
		default:
			return ""
		}
	}

	switch key {
	case "web":
		return "https://krewire.com"
	case "asset":
		return "https://krewire.com/assets"
	case "storage":
		return "https://krewire.com/storage"
	case "docs", "auth", "cloud", "dash", "course", "pkg", "open":
		return "https://" + key + ".krewire.com"
	default:
		return ""
	}
}
