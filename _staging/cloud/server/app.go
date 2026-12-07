package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	kauth "github.com/krewire/krewire/auth"
	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/rbac"
	"github.com/krewire/services/cloud/api"
	"github.com/krewire/services/cloud/billing"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/gateway"
	"github.com/krewire/services/cloud/runner"
	"github.com/krewire/services/cloud/supervisor"
)

// App coordinates the lifecycle of Krewire Cloud subsystems.
type App struct {
	cfg        *Config
	store      controlplane.Store
	persistent bool
	builder    *runner.Builder
	supervisor *supervisor.Supervisor
	router     *gateway.Router
	meter      *billing.Meter
	apiServer  *api.Server
	rootMux    http.Handler
}

// NewApp initializes all subsystems based on configuration.
func NewApp(cfg *Config) (*App, error) {
	var store controlplane.Store
	persistent := false
	if cfg.DBPath == ":memory:" {
		store = controlplane.NewMemoryStore()
	} else if cfg.DBPath != "" {
		sqliteStore, err := controlplane.NewSQLiteStore(cfg.DBPath)
		if err != nil {
			log.Printf("Warning: failed to initialize SQLiteStore at %q (%v), falling back to in-memory store\n", cfg.DBPath, err)
			store = controlplane.NewMemoryStore()
		} else {
			store = sqliteStore
			persistent = true
		}
	} else {
		store = controlplane.NewMemoryStore()
	}

	builder := runner.NewBuilderForTarget(cfg.BuildGOOS, cfg.BuildGOARCH)
	sup := supervisor.NewSupervisor(cfg.SupervisorStartPort)

	isolation, err := supervisor.IsolationFromEnv(os.Getenv)
	if err != nil {
		if persistent && store != nil {
			_ = store.Close()
		}
		return nil, fmt.Errorf("invalid workload isolation settings: %w", err)
	}
	if err := checkIsolationPolicy(isolation, cfg.DevAuth); err != nil {
		if persistent && store != nil {
			_ = store.Close()
		}
		return nil, err
	}
	// In strict_enforced mode this runs the sandbox preflight: the server
	// refuses to start on a host that cannot enforce the sandbox.
	if err := sup.SetIsolation(isolation); err != nil {
		if persistent && store != nil {
			_ = store.Close()
		}
		return nil, fmt.Errorf("cannot apply workload isolation: %w", err)
	}
	log.Print(describeIsolation(isolation))
	if os.Geteuid() == 0 && !isolation.RunAs {
		log.Printf("Warning: server runs as root and %s is not set, so workloads run as root", supervisor.EnvWorkloadUID)
	}

	router := gateway.NewRouterWithOptions(gateway.RouterOptions{
		BaseDomain:         cfg.BaseDomain,
		CertDir:            cfg.CertDir,
		StripCookies:       cfg.StripCookies,
		StripAuthorization: cfg.StripAuthorization,
	})
	meter := billing.NewMeter()

	authClient := kauth.NewClient(cfg.AuthURL)
	sessionStore := identity.NewMemorySessionStore()
	tokenStore := identity.NewMemoryTokenStore()
	tokenService := identity.NewTokenService(tokenStore, nil)
	userStore := identity.NewMemoryUserStore()
	auditLedger := audit.NewMemoryLedger()
	evaluator := rbac.NewEvaluator()

	if cfg.SourceRoot == "" {
		log.Println("CLOUD_SOURCE_ROOT is not set: POST /api/v1/deploy will refuse source_dir; Git webhook deploys still work")
	}

	apiServer := api.NewServer(api.Config{
		Store:        store,
		Builder:      builder,
		Supervisor:   sup,
		Router:       router,
		Meter:        meter,
		BaseDomain:   cfg.BaseDomain,
		SessionStore: sessionStore,
		TokenService: tokenService,
		UserStore:    userStore,
		AuditLedger:  auditLedger,
		Evaluator:    evaluator,
		AuthClient:   authClient,
		AuthURL:      cfg.AuthURL,
		LandingDir:   cfg.LandingDir,
		DevAuth:      cfg.DevAuth,
		SourceRoot:   cfg.SourceRoot,
	})

	apiHandler := apiServer.Handler()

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

		if isAuthPath || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" || host == "localhost" || host == "127.0.0.1" || host == cfg.BaseDomain {
			apiHandler.ServeHTTP(w, r)
			return
		}

		router.ServeHTTP(w, r)
	})

	return &App{
		cfg:        cfg,
		store:      store,
		persistent: persistent,
		builder:    builder,
		supervisor: sup,
		router:     router,
		meter:      meter,
		apiServer:  apiServer,
		rootMux:    rootMux,
	}, nil
}

// Run starts the Cloud HTTP daemon and manages graceful shutdown.
func (a *App) Run(ctx context.Context) error {
	if a.persistent && a.store != nil {
		defer a.store.Close()
	}

	server := &http.Server{
		Addr:              ":" + a.cfg.Port,
		Handler:           a.rootMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1MB per ADR-D1F3N
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	go func() {
		fmt.Printf("Krewire Cloud listening on http://0.0.0.0:%s (Base Domain: %s)\n", a.cfg.Port, a.cfg.BaseDomain)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "Server failed: %v\n", err)
			os.Exit(1)
		}
	}()

	restoreCtx, cancelRestore := context.WithCancel(ctx)
	restoreDone := make(chan struct{})
	switch {
	case !a.cfg.RestoreOnStart:
		log.Println("CLOUD_RESTORE_ON_START=false: workloads that were running before the restart stay stopped")
		close(restoreDone)
	case !a.persistent:
		log.Println("Workload restore needs a SQLite store (CLOUD_DB_PATH); the in-memory store has nothing to restore")
		close(restoreDone)
	default:
		go func() {
			defer close(restoreDone)
			results := a.apiServer.RestoreWorkloads(restoreCtx)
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

	sCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(sCtx); err != nil {
		fmt.Fprintf(os.Stderr, "Shutdown error: %v\n", err)
	}

	a.supervisor.DrainAll(a.cfg.DrainTimeout)
	a.router.Close()

	fmt.Println("Krewire Cloud stopped.")
	return nil
}

// checkIsolationPolicy rejects isolation settings that are unsafe outside
// local development. permissive_dev runs untrusted tenants as host
// processes, so it is only accepted together with development
// authentication (CLOUD_DEV_AUTH=true or --dev-auth).
func checkIsolationPolicy(iso supervisor.Isolation, devAuth bool) error {
	if iso.Mode == supervisor.IsolationModePermissiveDev && !devAuth {
		return fmt.Errorf("%s=%s runs untrusted tenants as host processes and is only allowed with CLOUD_DEV_AUTH=true",
			supervisor.EnvIsolationMode, supervisor.IsolationModePermissiveDev)
	}
	return nil
}

// describeIsolation is the startup log line naming the active boundary.
func describeIsolation(iso supervisor.Isolation) string {
	switch iso.Mode {
	case supervisor.IsolationModeStrictEnforced:
		p := iso.Sandbox
		egress := "denied"
		if len(p.EgressAllow) > 0 {
			egress = fmt.Sprintf("%d allow-listed destinations", len(p.EgressAllow))
		}
		return fmt.Sprintf("Workload isolation: strict_enforced, every workload in the namespace sandbox "+
			"(memory %d MiB, cpu %d%%, pids %d, /tmp %d MiB, egress %s)", p.MemoryMB, p.CPUPercent, p.PIDs, p.TmpMB, egress)
	case supervisor.IsolationModePermissiveDev:
		return "Workload isolation: permissive_dev, every tenant runs as a host process (development only)"
	default:
		return "Workload isolation: trusted_only, trusted tenants run as host processes, untrusted tenants are rejected"
	}
}
