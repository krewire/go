package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/krewire/auth/pkg/audit"
	"github.com/krewire/auth/pkg/identity"
	"github.com/krewire/auth/pkg/rbac"
	"github.com/krewire/cloud"
	"github.com/krewire/cloud/pkg/api"
	"github.com/krewire/cloud/pkg/billing"
	"github.com/krewire/cloud/pkg/controlplane"
	"github.com/krewire/cloud/pkg/gateway"
	"github.com/krewire/cloud/pkg/runner"
	"github.com/krewire/cloud/pkg/supervisor"
	kauth "github.com/krewire/krewire/pkg/auth"
)

const (
	// DefaultServerPort is the default edge HTTP/HTTPS listen port.
	DefaultServerPort = "8443"

	// DefaultBaseDomain is the default base hostname for multi-tenant deployments.
	DefaultBaseDomain = "krewire.dev"

	// DefaultSupervisorStartPort is the initial port range offset for workload instances.
	DefaultSupervisorStartPort = 20000
)

func main() {
	fmt.Printf("Starting Krewire Cloud PaaS Engine v%s...\n", cloud.Version)

	port := os.Getenv("PORT")
	if port == "" {
		port = DefaultServerPort
	}

	baseDomain := os.Getenv("CLOUD_DOMAIN")
	if baseDomain == "" {
		baseDomain = DefaultBaseDomain
	}

	// 1. Initialize Subsystems
	dbPath := os.Getenv("CLOUD_DB_PATH")
	var store controlplane.Store
	persistent := false
	if dbPath == ":memory:" {
		store = controlplane.NewMemoryStore()
	} else {
		sqliteStore, err := controlplane.NewSQLiteStore(dbPath)
		if err != nil {
			log.Printf("Warning: failed to initialize SQLiteStore at %q (%v), falling back to in-memory store\n", dbPath, err)
			store = controlplane.NewMemoryStore()
		} else {
			store = sqliteStore
			persistent = true
			defer store.Close()
		}
	}
	// Workloads run on this host, so builds target the host platform unless
	// CLOUD_BUILD_GOOS / CLOUD_BUILD_GOARCH override it.
	builder := runner.NewBuilderForTarget(os.Getenv("CLOUD_BUILD_GOOS"), os.Getenv("CLOUD_BUILD_GOARCH"))
	sup := supervisor.NewSupervisor(DefaultSupervisorStartPort)
	isolation, err := supervisor.IsolationFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("Invalid workload isolation settings: %v", err)
	}
	if err := sup.SetIsolation(isolation); err != nil {
		log.Fatalf("Cannot apply workload isolation: %v", err)
	}
	if os.Geteuid() == 0 && !isolation.RunAs {
		log.Printf("Warning: server runs as root and %s is not set, so workloads run as root", supervisor.EnvWorkloadUID)
	}
	router := gateway.NewRouterWithOptions(gateway.RouterOptions{
		BaseDomain:         baseDomain,
		CertDir:            os.Getenv("CLOUD_CERT_DIR"),
		StripCookies:       stripCookiesFromEnv(),
		StripAuthorization: os.Getenv("CLOUD_GATEWAY_STRIP_AUTHORIZATION") == "true",
	})
	meter := billing.NewMeter()

	devAuth := os.Getenv("CLOUD_DEV_AUTH") == "true"
	for _, arg := range os.Args[1:] {
		if arg == "--dev-auth" || arg == "-dev-auth" {
			devAuth = true
		}
	}

	authURL := os.Getenv("AUTH_URL")
	if authURL == "" {
		authURL = "https://auth.krewire.com"
	}
	authClient := kauth.NewClient(authURL)

	sessionStore := identity.NewMemorySessionStore()
	tokenStore := identity.NewMemoryTokenStore()
	tokenService := identity.NewTokenService(tokenStore, nil)
	userStore := identity.NewMemoryUserStore()
	auditLedger := audit.NewMemoryLedger()
	evaluator := rbac.NewEvaluator()

	landingDir := os.Getenv("CLOUD_LANDING_DIR")
	if landingDir == "" {
		candidates := []string{
			"/app/landing",
			"apps/landing/.krewire/build",
			"../apps/landing/.krewire/build",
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
	if sourceRoot == "" {
		log.Println("CLOUD_SOURCE_ROOT is not set: POST /api/v1/deploy will refuse source_dir; Git webhook deploys still work")
	}

	apiServer := api.NewServer(api.Config{
		Store:        store,
		Builder:      builder,
		Supervisor:   sup,
		Router:       router,
		Meter:        meter,
		BaseDomain:   baseDomain,
		SessionStore: sessionStore,
		TokenService: tokenService,
		UserStore:    userStore,
		AuditLedger:  auditLedger,
		Evaluator:    evaluator,
		AuthClient:   authClient,
		AuthURL:      authURL,
		LandingDir:   landingDir,
		DevAuth:      devAuth,
		SourceRoot:   sourceRoot,
	})

	apiHandler := apiServer.Handler()

	// 2. Hybrid Edge Multiplexer
	// Routes /api/*, /healthz, web console or cloud host to API; routes all subdomains & custom domains to Gateway
	rootMux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if idx := strings.IndexByte(host, ':'); idx != -1 {
			host = host[:idx]
		}

		isAuthPath := strings.HasPrefix(r.URL.Path, "/login") ||
			strings.HasPrefix(r.URL.Path, "/register") ||
			strings.HasPrefix(r.URL.Path, "/logout") ||
			strings.HasPrefix(r.URL.Path, "/2fa") ||
			strings.HasPrefix(r.URL.Path, "/console") ||
			strings.HasPrefix(r.URL.Path, "/auth/")

		// API requests, web console auth, or root controlplane domain
		if isAuthPath || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" || host == "localhost" || host == "127.0.0.1" || host == baseDomain {
			apiHandler.ServeHTTP(w, r)
			return
		}

		// Reverse proxy to tenant workload
		router.ServeHTTP(w, r)
	})

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           rootMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1MB per ADR-D1F3N
	}

	// Graceful shutdown channel
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	go func() {
		fmt.Printf("Krewire Cloud listening on http://0.0.0.0:%s (Base Domain: %s)\n", port, baseDomain)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "Server failed: %v\n", err)
			os.Exit(1)
		}
	}()

	// Restore the workloads that were running before the last stop. It runs
	// beside the listener; restored hosts answer 404 until their workload
	// passes its health probe.
	restoreCtx, cancelRestore := context.WithCancel(context.Background())
	restoreDone := make(chan struct{})
	switch {
	case !restoreOnStart():
		log.Println("CLOUD_RESTORE_ON_START=false: workloads that were running before the restart stay stopped")
		close(restoreDone)
	case !persistent:
		log.Println("Workload restore needs a SQLite store (CLOUD_DB_PATH); the in-memory store has nothing to restore")
		close(restoreDone)
	default:
		go func() {
			defer close(restoreDone)
			results := apiServer.RestoreWorkloads(restoreCtx)
			restored := 0
			for _, r := range results {
				if r.Restored {
					restored++
				}
			}
			log.Printf("Restore finished: %d of %d workloads running", restored, len(results))
		}()
	}

	<-shutdown
	fmt.Println("\nShutting down Krewire Cloud gracefully...")

	cancelRestore()
	<-restoreDone

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Shutdown error: %v\n", err)
	}

	// Gracefully drain all supervised workloads with SIGTERM before SIGKILL.
	// Deployment records are left untouched, so their desired state stays
	// running and the next start restores them.
	sup.DrainAll(drainTimeout())
	router.Close()

	fmt.Println("Krewire Cloud stopped.")
}

// restoreOnStart reads CLOUD_RESTORE_ON_START (default true).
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

// drainTimeout resolves the workload drain budget from CLOUD_DRAIN_TIMEOUT.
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

// stripCookiesFromEnv reads CLOUD_GATEWAY_STRIP_COOKIES, a comma-separated
// list of cookie names the gateway removes before proxying to workloads.
// Unset keeps gateway.DefaultStripCookies; the list replaces the default, so
// include krewire_session when overriding it.
func stripCookiesFromEnv() []string {
	raw, ok := os.LookupEnv("CLOUD_GATEWAY_STRIP_COOKIES")
	if !ok {
		return nil
	}
	names := []string{}
	for _, n := range strings.Split(raw, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	return names
}
