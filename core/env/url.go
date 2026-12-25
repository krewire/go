package env

import (
	"os"
	"strings"
)

// URLResolver resolves runtime service URLs using domain-agnostic precedence:
//  1. .env / process environment (<SERVICE>_URL, APP_URL for web/home/site, ASSETS_URL for asset/assets)
//  2. Application config overrides (Config)
//  3. Application container defaults (Container)
//  4. Caller-supplied fallback defaults (Defaults)
//  5. Derivation from BaseURL / APP_URL (for web, asset, storage) and BaseDomain / APP_BASE_DOMAIN (for subdomains)
type URLResolver struct {
	// TargetEnv selects the target environment name (defaults to APP_ENV).
	TargetEnv string

	// BaseURL is the root application URL (falls back to APP_URL).
	BaseURL string

	// BaseDomain is the root domain used to derive service subdomains (falls back to APP_BASE_DOMAIN).
	// For example, "example.com" resolves "docs" to "https://docs.example.com".
	BaseDomain string

	// EnvLookup reads environment variables; defaults to os.Getenv.
	EnvLookup func(string) string

	// Config holds base URLs loaded from application config keyed by service name.
	Config map[string]string

	// Container holds base URLs provided by the container runtime keyed by service name.
	Container map[string]string

	// Defaults holds caller-supplied fallback base URLs keyed by service name.
	Defaults map[string]string
}

// ServiceURL resolves a service URL using process environment variables first,
// then APP_URL / APP_BASE_DOMAIN derivation.
func ServiceURL(service string, parts ...string) string {
	return (URLResolver{}).ServiceURL(service, parts...)
}

// AssetURL resolves a static asset URL using ASSET_URL / ASSETS_URL first,
// then APP_URL + "/assets" (or "https://" + APP_BASE_DOMAIN + "/assets").
func AssetURL(parts ...string) string {
	return (URLResolver{}).AssetURL(parts...)
}

// StorageURL resolves a storage/media URL using STORAGE_URL first,
// then APP_URL + "/storage" (or "https://" + APP_BASE_DOMAIN + "/storage").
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

// ServiceURL resolves the base URL for service using the configured precedence,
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

	// 4. caller defaults
	if v := lookupMap(r.Defaults, key); v != "" {
		return v
	}

	// 5. derive from BaseURL / APP_URL or BaseDomain / APP_BASE_DOMAIN
	baseURL := strings.TrimRight(strings.TrimSpace(r.BaseURL), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(r.lookupEnv("APP_URL"), "/")
	}
	baseDomain := strings.TrimSpace(r.BaseDomain)
	if baseDomain == "" {
		baseDomain = r.lookupEnv("APP_BASE_DOMAIN")
	}

	switch key {
	case "web":
		if baseURL != "" {
			return baseURL
		}
		if baseDomain != "" {
			return joinSchemeHost(baseDomain, "")
		}
	case "asset":
		if baseURL != "" {
			return baseURL + "/assets"
		}
		if baseDomain != "" {
			return joinSchemeHost(baseDomain, "") + "/assets"
		}
	case "storage":
		if baseURL != "" {
			return baseURL + "/storage"
		}
		if baseDomain != "" {
			return joinSchemeHost(baseDomain, "") + "/storage"
		}
	default:
		if baseDomain != "" {
			return joinSchemeHost(baseDomain, key)
		}
	}

	return DefaultServiceBase(r.effectiveEnv(), key)
}

func (r URLResolver) effectiveEnv() string {
	target := strings.ToLower(strings.TrimSpace(r.TargetEnv))
	if target == "" {
		target = strings.ToLower(r.lookupEnv("APP_ENV"))
	}
	return target
}

func joinSchemeHost(baseDomain, subdomain string) string {
	scheme := "https://"
	host := strings.TrimRight(baseDomain, "/")
	if strings.HasPrefix(host, "http://") {
		scheme = "http://"
		host = strings.TrimPrefix(host, "http://")
	} else if strings.HasPrefix(host, "https://") {
		host = strings.TrimPrefix(host, "https://")
	}
	host = strings.Trim(host, ".")
	if host == "" {
		return ""
	}
	if subdomain != "" {
		return scheme + subdomain + "." + host
	}
	return scheme + host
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

// DefaultServiceBase returns the library default base URL for a service.
// It intentionally returns "" because service domains are application-specific
// and must be supplied via <SERVICE>_URL, APP_URL, APP_BASE_DOMAIN, Config,
// Container, or Defaults.
func DefaultServiceBase(_, _ string) string {
	return ""
}
