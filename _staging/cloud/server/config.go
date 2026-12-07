package main

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultServerPort is the default edge HTTP/HTTPS listen port.
	DefaultServerPort = "8443"

	// DefaultBaseDomain is the default base hostname for multi-tenant deployments.
	DefaultBaseDomain = "krewire.dev"

	// DefaultSupervisorStartPort is the initial port range offset for workload instances.
	DefaultSupervisorStartPort = 20000
)

// Config encapsulates configuration for the Cloud server.
type Config struct {
	Port                string
	BaseDomain          string
	DBPath              string
	CertDir             string
	StripCookies        []string
	StripAuthorization  bool
	BuildGOOS           string
	BuildGOARCH         string
	SupervisorStartPort int
	DevAuth             bool
	AuthURL             string
	LandingDir          string
	SourceRoot          string
	RestoreOnStart      bool
	DrainTimeout        time.Duration
}

// LoadConfig reads settings from the environment.
func LoadConfig() (*Config, error) {
	port := os.Getenv("PORT")
	if port == "" {
		port = DefaultServerPort
	}

	baseDomain := os.Getenv("CLOUD_DOMAIN")
	if baseDomain == "" {
		baseDomain = DefaultBaseDomain
	}

	authURL := os.Getenv("AUTH_URL")
	if authURL == "" {
		authURL = "https://auth.krewire.com"
	}

	devAuth := os.Getenv("CLOUD_DEV_AUTH") == "true"
	for _, arg := range os.Args[1:] {
		if arg == "--dev-auth" || arg == "-dev-auth" {
			devAuth = true
		}
	}

	landingDir := os.Getenv("CLOUD_LANDING_DIR")
	if landingDir == "" {
		candidates := []string{
			"/app/landing",
			"landing/.krewire/build",
			"apps/landing/.krewire/build",
			"../landing/.krewire/build",
			"../apps/landing/.krewire/build",
			"../../cloud/landing/.krewire/build",
			"../../cloud/apps/landing/.krewire/build",
		}
		for _, c := range candidates {
			if fi, err := os.Stat(c); err == nil && fi.IsDir() {
				landingDir = c
				break
			}
		}
	}

	sourceRoot := strings.TrimSpace(os.Getenv("CLOUD_SOURCE_ROOT"))

	return &Config{
		Port:                port,
		BaseDomain:          baseDomain,
		DBPath:              os.Getenv("CLOUD_DB_PATH"),
		CertDir:             os.Getenv("CLOUD_CERT_DIR"),
		StripCookies:        stripCookiesFromEnv(),
		StripAuthorization:  os.Getenv("CLOUD_GATEWAY_STRIP_AUTHORIZATION") == "true",
		BuildGOOS:           os.Getenv("CLOUD_BUILD_GOOS"),
		BuildGOARCH:         os.Getenv("CLOUD_BUILD_GOARCH"),
		SupervisorStartPort: DefaultSupervisorStartPort,
		DevAuth:             devAuth,
		AuthURL:             authURL,
		LandingDir:          landingDir,
		SourceRoot:          sourceRoot,
		RestoreOnStart:      restoreOnStart(),
		DrainTimeout:        drainTimeout(),
	}, nil
}

func restoreOnStart() bool {
	raw := strings.TrimSpace(os.Getenv("CLOUD_RESTORE_ON_START"))
	if raw == "" {
		return true
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		log.Printf("Warning: invalid CLOUD_RESTORE_ON_START %q, using true\n", raw)
		return true
	}
	return v
}

func drainTimeout() time.Duration {
	const fallback = 10 * time.Second
	raw := strings.TrimSpace(os.Getenv("CLOUD_DRAIN_TIMEOUT"))
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		log.Printf("Warning: invalid CLOUD_DRAIN_TIMEOUT %q, using %s\n", raw, fallback)
		return fallback
	}
	return d
}

func stripCookiesFromEnv() []string {
	raw, ok := os.LookupEnv("CLOUD_GATEWAY_STRIP_COOKIES")
	if !ok {
		return nil
	}
	var names []string
	for _, n := range strings.Split(raw, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	return names
}
