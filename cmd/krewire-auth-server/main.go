// Command krewire-auth-server runs the Krewire identity platform daemon:
// session-based web authentication, API userinfo, and OIDC discovery.
package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/krewire/auth"
	"github.com/krewire/auth/pkg/audit"
	"github.com/krewire/auth/pkg/identity"
	"github.com/krewire/auth/pkg/middleware"
	"github.com/krewire/auth/pkg/state"
	"github.com/krewire/auth/pkg/webauth"
	"github.com/krewire/krewire/pkg/env"
	"github.com/krewire/krewire/pkg/log"

	// Database drivers registered for runtime selection via AUTH_DATABASE_DRIVER.
	_ "github.com/jackc/pgx/v5/stdlib" // pgx
	_ "modernc.org/sqlite"             // sqlite
)

const (
	// DefaultServerPort is the default HTTP listen port for the identity daemon.
	DefaultServerPort = "8088"

	// DefaultBrandName is the default brand label displayed across web flows.
	DefaultBrandName = "Krewire ID"

	// DefaultTenantID is the default workspace tenant identifier.
	DefaultTenantID = "default"

	// DefaultDatabaseDriver is the fallback SQL engine for persistence.
	DefaultDatabaseDriver = "sqlite"

	// DefaultSessionCookieName is the cookie identifier storing the auth token.
	DefaultSessionCookieName = "krewire_session"

	// DefaultSessionDuration is the validity window for newly issued sessions.
	DefaultSessionDuration = 14 * 24 * time.Hour

	// DefaultLoginRedirect is the landing route following successful
	// authentication without return_to: the signed-in account page.
	DefaultLoginRedirect = "/account"

	// DefaultReadTimeout is the maximum duration for reading the entire request.
	DefaultReadTimeout = 15 * time.Second

	// DefaultWriteTimeout is the maximum duration before timing out writes of the response.
	DefaultWriteTimeout = 30 * time.Second

	// DefaultIdleTimeout is the maximum amount of time to wait for the next request.
	DefaultIdleTimeout = 60 * time.Second

	// DefaultShutdownTimeout is the maximum time allowed for in-flight requests to complete.
	DefaultShutdownTimeout = 5 * time.Second

	// DefaultMigrationTimeout is the maximum duration allocated for SQL schema migration.
	DefaultMigrationTimeout = 10 * time.Second

	// SQLite connection pool parameters.
	DefaultSQLiteMaxOpenConns    = 25
	DefaultSQLiteMaxIdleConns    = 5
	DefaultSQLiteConnMaxLifetime = 10 * time.Minute

	// Remote DB connection pool parameters.
	DefaultRemoteMaxOpenConns    = 25
	DefaultRemoteMaxIdleConns    = 10
	DefaultRemoteConnMaxIdleTime = 5 * time.Minute
	DefaultRemoteConnMaxLifetime = 30 * time.Minute
)

func main() {
	// 0. Structured logging: JSON in production, text elsewhere.
	debug := envFlag("AUTH_DEBUG", "KREWARE_DEBUG")
	runtimeEnv, err := env.ParseEnv(os.Getenv("KREWARE_ENV"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "auth-server: %v\n", err)
		os.Exit(1)
	}
	logger := log.Install(runtimeEnv, debug)
	logger.Info("starting auth server", "version", auth.Version)

	cfg, err := loadConfig(logger)
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	// 1. Persistence layer.
	db, userStore, sessionStore, err := openStores(logger, cfg)
	if err != nil {
		logger.Error("failed to open stores", "error", err)
		os.Exit(1)
	}

	// 1b. Shared short-lived state: rate limits, 2FA challenges, reset
	// tokens. Replicas must share it (AUTH_STATE_STORE=redis or sql).
	stateStore, err := openStateStore(logger, cfg, db)
	if err != nil {
		logger.Error("failed to open state store", "error", err)
		os.Exit(1)
	}
	resetStore := identity.NewStateResetTokenStore(stateStore)
	auditLedger := audit.NewMemoryLedger()

	// 2. WebAuth handler.
	webHandler := webauth.NewHandler(webauth.Config{
		BrandName:          cfg.brand,
		DefaultTenantID:    cfg.defaultTenant,
		UserStore:          userStore,
		SessionStore:       sessionStore,
		ResetTokenStore:    resetStore,
		StateStore:         stateStore,
		CookieName:         DefaultSessionCookieName,
		CookieDomain:       cfg.cookieDomain,
		ClearCookieDomains: cfg.clearCookieDomains,
		RateLimit:          cfg.rateLimit,
		DisableSignup:      !cfg.allowSignup,
		SignupRoles:        cfg.signupRoles,
		SessionDuration:    DefaultSessionDuration,
		LoginRedirect:      DefaultLoginRedirect,
		Audit:              auditLedger,
		ClientIPFrom:       middleware.ClientIP,
		SecureFrom:         middleware.IsSecure,
		Issuer:             cfg.publicURL,
		// No mail transport is implemented. Message bodies carry live
		// password-reset tokens, so they are only written to the log when
		// debug logging is explicitly enabled (AUTH_DEBUG), never by default.
		EmailSender: func(toEmail, subject, body string) error {
			logger.Info("email outbox: no mail transport configured; message not delivered",
				"to", toEmail, "subject", subject)
			logger.Debug("email outbox body", "to", toEmail, "body", body)
			return nil
		},
	})

	mux := http.NewServeMux()
	webHandler.RegisterRoutes(mux)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"healthy","service":"krewire-auth-server"}`))
	})

	landingDir := os.Getenv("AUTH_LANDING_DIR")
	if landingDir == "" {
		candidates := []string{
			"/app/landing",
			"apps/landing/.krewire/build",
			"../apps/landing/.krewire/build",
			"../../auth/apps/landing/.krewire/build",
		}
		for _, c := range candidates {
			if fi, err := os.Stat(c); err == nil && fi.IsDir() {
				landingDir = c
				break
			}
		}
	}

	if landingDir != "" {
		landingFS := http.FileServer(http.Dir(landingDir))
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				landingFS.ServeHTTP(w, r)
				return
			}
			target := filepath.Join(landingDir, filepath.Clean(r.URL.Path))
			if fi, err := os.Stat(target); err == nil && !fi.IsDir() {
				landingFS.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
		})
	} else {
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			// /account shows the signed-in user or sends the browser to /login.
			http.Redirect(w, r, DefaultLoginRedirect, http.StatusFound)
		})
	}

	// 3. Request logging + trusted proxy handling wrap the entire mux.
	handler := logRequests(logger)(middleware.TrustProxy(cfg.trustProxy)(mux))

	server := &http.Server{
		Addr:         ":" + cfg.port,
		Handler:      handler,
		ReadTimeout:  DefaultReadTimeout,
		WriteTimeout: DefaultWriteTimeout,
		IdleTimeout:  DefaultIdleTimeout,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	listenErr := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", server.Addr, "tls", cfg.hasTLS(), "trust_proxy", cfg.trustProxy,
			"database", cfg.dsn != "", "issuer", cfg.publicURL)
		if cfg.hasTLS() {
			listenErr <- server.ListenAndServeTLS(cfg.tlsCert, cfg.tlsKey)
			return
		}
		listenErr <- server.ListenAndServe()
	}()

	select {
	case sig := <-shutdown:
		logger.Info("shutting down", "signal", sig.String())
	case err := <-listenErr:
		if err != nil && err != http.ErrServerClosed {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		logger.Error("shutdown error", "error", err)
	}
	if db != nil {
		if err := db.Close(); err != nil {
			logger.Error("failed to close database", "error", err)
		}
	}
	logger.Info("auth server stopped")
}

// config is the resolved runtime configuration of the auth server.
type config struct {
	port          string
	brand         string
	defaultTenant string
	driver        string
	dsn           string
	tlsCert       string
	tlsKey        string
	trustProxy    bool
	publicURL     string
	cookieDomain  string
	// clearCookieDomains lists Domain attributes under which stale session
	// cookies are expired on sign-in and sign-out (migration aid).
	clearCookieDomains []string
	rateLimit          webauth.RateLimitConfig
	// mfaKey (AUTH_MFA_ENCRYPTION_KEY) seals TOTP secrets in the database.
	mfaKey []byte
	// allowSignup (AUTH_ALLOW_SIGNUP, default true) keeps /register open.
	allowSignup bool
	// signupRoles (AUTH_SIGNUP_ROLES, default "developer") are granted to
	// self-registered users.
	signupRoles []string
	// stateStore (AUTH_STATE_STORE) selects where rate-limit counters, 2FA
	// challenges and reset tokens live: "memory", "sql" or "redis". Empty
	// follows the session store: "sql" with AUTH_DATABASE_DSN, else
	// "memory".
	stateStore string
	// redisURL (AUTH_REDIS_URL) is the Redis server for stateStore=redis.
	redisURL string
}

func (c *config) hasTLS() bool { return c.tlsCert != "" && c.tlsKey != "" }

// loadConfig resolves settings from the environment.
func loadConfig(logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
}) (*config, error) {
	c := &config{
		port:          envOr("PORT", DefaultServerPort),
		brand:         envOr("AUTH_BRAND", DefaultBrandName),
		defaultTenant: envOr("DEFAULT_TENANT", DefaultTenantID),
		driver:        envOr("AUTH_DATABASE_DRIVER", DefaultDatabaseDriver),
		dsn:           strings.TrimSpace(os.Getenv("AUTH_DATABASE_DSN")),
		tlsCert:       os.Getenv("AUTH_TLS_CERT"),
		tlsKey:        os.Getenv("AUTH_TLS_KEY"),
		trustProxy:    envFlag("AUTH_TRUST_PROXY"),
		publicURL:     strings.TrimSuffix(strings.TrimRight(os.Getenv("AUTH_PUBLIC_URL"), " "), "/"),
		cookieDomain:  strings.TrimSpace(os.Getenv("AUTH_COOKIE_DOMAIN")),
	}
	// The session cookie is host-only unless AUTH_COOKIE_DOMAIN opts into a
	// shared parent domain. A Domain attribute sends the session token to
	// every host under that domain, so no default is derived from the URL.
	if err := validateCookieDomain(c.cookieDomain); err != nil {
		return nil, err
	}
	for _, d := range splitList(os.Getenv("AUTH_COOKIE_CLEAR_DOMAINS")) {
		if err := validateCookieDomain(d); err != nil {
			return nil, fmt.Errorf("AUTH_COOKIE_CLEAR_DOMAINS: %w", err)
		}
		c.clearCookieDomains = append(c.clearCookieDomains, d)
	}
	if c.cookieDomain != "" {
		logger.Warn("session cookie shared with every host under AUTH_COOKIE_DOMAIN; those hosts receive raw session tokens",
			"domain", c.cookieDomain)
	}
	if raw := strings.TrimSpace(os.Getenv("AUTH_MFA_ENCRYPTION_KEY")); raw != "" {
		key, err := decodeKey(raw)
		if err != nil {
			return nil, fmt.Errorf("AUTH_MFA_ENCRYPTION_KEY: %w", err)
		}
		c.mfaKey = key
	}
	c.allowSignup = true
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_ALLOW_SIGNUP"))) {
	case "", "1", "true", "yes", "on":
	case "0", "false", "no", "off":
		c.allowSignup = false
	default:
		return nil, fmt.Errorf("AUTH_ALLOW_SIGNUP: expected true or false, got %q", os.Getenv("AUTH_ALLOW_SIGNUP"))
	}
	c.signupRoles = []string{"developer"}
	if raw, ok := os.LookupEnv("AUTH_SIGNUP_ROLES"); ok {
		c.signupRoles = splitList(raw)
		if c.signupRoles == nil {
			c.signupRoles = []string{}
		}
	}
	c.stateStore = strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_STATE_STORE")))
	c.redisURL = strings.TrimSpace(os.Getenv("AUTH_REDIS_URL"))
	switch c.stateStore {
	case "":
		c.stateStore = "memory"
		if c.dsn != "" {
			c.stateStore = "sql"
		}
	case "memory":
	case "sql":
		if c.dsn == "" {
			return nil, fmt.Errorf("AUTH_STATE_STORE=sql requires AUTH_DATABASE_DSN")
		}
	case "redis":
		if c.redisURL == "" {
			return nil, fmt.Errorf("AUTH_STATE_STORE=redis requires AUTH_REDIS_URL")
		}
		if _, err := state.ParseRedisURL(c.redisURL); err != nil {
			return nil, fmt.Errorf("AUTH_REDIS_URL: %w", err)
		}
	default:
		return nil, fmt.Errorf("AUTH_STATE_STORE: expected memory, sql or redis, got %q", os.Getenv("AUTH_STATE_STORE"))
	}
	rl, err := loadRateLimit()
	if err != nil {
		return nil, err
	}
	c.rateLimit = rl
	if rl.Disabled {
		logger.Warn("rate limiting disabled (AUTH_RATE_LIMIT=off)")
	}
	if (c.tlsCert == "") != (c.tlsKey == "") {
		return nil, fmt.Errorf("AUTH_TLS_CERT and AUTH_TLS_KEY must be set together")
	}
	if c.hasTLS() && c.trustProxy {
		logger.Warn("behind a reverse proxy; AUTH_TLS_CERT is ignored when traffic is terminated upstream")
	}
	return c, nil
}

// openStores returns the optional persistent database handle and the user and
// session stores backed by it. Without AUTH_DATABASE_DSN the server falls back
// to in-memory stores for frictionless local development.
func openStores(logger interface {
	Info(msg string, args ...any)
}, cfg *config) (*sql.DB, identity.UserStore, identity.SessionStore, error) {
	if cfg.dsn == "" {
		logger.Info("no AUTH_DATABASE_DSN configured; using in-memory stores")
		return nil, identity.NewMemoryUserStore(), identity.NewMemorySessionStore(), nil
	}

	db, err := sql.Open(sqlDriverName(cfg.driver), cfg.dsn)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open %s database: %v", cfg.driver, err)
	}

	if strings.Contains(cfg.driver, "sqlite") {
		if cfg.dsn == ":memory:" || strings.Contains(cfg.dsn, "mode=memory") {
			db.SetMaxOpenConns(1)
		} else {
			db.SetMaxOpenConns(DefaultSQLiteMaxOpenConns)
			db.SetMaxIdleConns(DefaultSQLiteMaxIdleConns)
			db.SetConnMaxLifetime(DefaultSQLiteConnMaxLifetime)
		}

		pragmas := `
			PRAGMA journal_mode=WAL;
			PRAGMA busy_timeout=5000;
			PRAGMA foreign_keys=ON;
			PRAGMA synchronous=NORMAL;
		`
		if _, err := db.Exec(pragmas); err != nil {
			_ = db.Close()
			return nil, nil, nil, fmt.Errorf("apply sqlite pragmas: %w", err)
		}
	} else {
		db.SetMaxOpenConns(DefaultRemoteMaxOpenConns)
		db.SetMaxIdleConns(DefaultRemoteMaxIdleConns)
		db.SetConnMaxIdleTime(DefaultRemoteConnMaxIdleTime)
		db.SetConnMaxLifetime(DefaultRemoteConnMaxLifetime)
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultMigrationTimeout)
	defer cancel()
	if err := identity.MigrateSQL(ctx, db, cfg.driver); err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}

	users, err := identity.NewSQLUserStore(db, cfg.driver)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}
	if cfg.mfaKey != nil {
		if err := users.SetSecretKey(cfg.mfaKey); err != nil {
			_ = db.Close()
			return nil, nil, nil, err
		}
		n, err := users.EncryptMFASecrets(ctx)
		if err != nil {
			_ = db.Close()
			return nil, nil, nil, err
		}
		logger.Info("TOTP secrets encrypted at rest", "rewritten", n)
	}
	sessions, err := identity.NewSQLSessionStore(db, cfg.driver)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}
	logger.Info("persistent stores ready", "driver", cfg.driver)
	return db, users, sessions, nil
}

// openStateStore returns the store for rate-limit counters, pending 2FA
// challenges and password reset tokens, selected by cfg.stateStore. The
// SQL store reuses the identity database handle.
func openStateStore(logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
}, cfg *config, db *sql.DB) (state.Store, error) {
	switch cfg.stateStore {
	case "sql":
		if db == nil {
			return nil, fmt.Errorf("AUTH_STATE_STORE=sql requires AUTH_DATABASE_DSN")
		}
		s, err := state.NewSQL(db, cfg.driver)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), DefaultMigrationTimeout)
		defer cancel()
		if err := s.Migrate(ctx); err != nil {
			return nil, err
		}
		logger.Info("shared state store ready", "backend", "sql", "driver", cfg.driver)
		return s, nil
	case "redis":
		opts, err := state.ParseRedisURL(cfg.redisURL)
		if err != nil {
			return nil, fmt.Errorf("AUTH_REDIS_URL: %w", err)
		}
		r := state.NewRedis(opts)
		ctx, cancel := context.WithTimeout(context.Background(), DefaultMigrationTimeout)
		defer cancel()
		if err := r.Ping(ctx); err != nil {
			return nil, err
		}
		logger.Info("shared state store ready", "backend", "redis", "addr", opts.Addr, "tls", opts.TLS != nil)
		return r, nil
	default:
		logger.Warn("rate limits, 2FA challenges and reset tokens are kept in process memory; run a single replica or set AUTH_STATE_STORE=redis|sql")
		return state.NewMemory(), nil
	}
}

// sqlDriverName maps the accepted AUTH_DATABASE_DRIVER aliases onto the
// database/sql driver names actually registered by this binary: modernc
// registers "sqlite" and pgx registers "pgx".
func sqlDriverName(driver string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sqlite", "sqlite3":
		return "sqlite"
	case "pgx", "postgres", "postgresql":
		return "pgx"
	default:
		return driver
	}
}

// logRequests emits one structured record per completed request.
func logRequests(logger interface {
	Info(msg string, args ...any)
}) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lrw := &loggingResponseWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(lrw, r)
			logger.Info("request", "method", r.Method, "path", r.URL.Path,
				"status", lrw.status, "ip", middleware.ClientIP(r))
		})
	}
}

// loggingResponseWriter captures the response status for request logging.
type loggingResponseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *loggingResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// decodeKey parses a 32-byte key given as hex or (raw or padded, standard or
// URL-safe) base64.
func decodeKey(raw string) ([]byte, error) {
	if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, fmt.Errorf("expected 32 bytes encoded as hex or base64 (e.g. openssl rand -base64 32)")
}

// loadRateLimit reads AUTH_RATE_LIMIT (on by default; "off", "false", "0"
// or "no" disable it), AUTH_RATE_LIMIT_WINDOW (Go duration),
// AUTH_RATE_LIMIT_PER_IP and AUTH_RATE_LIMIT_PER_ACCOUNT. Unset values use
// the webauth defaults.
func loadRateLimit() (webauth.RateLimitConfig, error) {
	var rl webauth.RateLimitConfig
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_RATE_LIMIT"))) {
	case "off", "false", "0", "no":
		rl.Disabled = true
	}
	if v := strings.TrimSpace(os.Getenv("AUTH_RATE_LIMIT_WINDOW")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return rl, fmt.Errorf("AUTH_RATE_LIMIT_WINDOW: invalid duration %q", v)
		}
		rl.Window = d
	}
	for key, dst := range map[string]*int{"AUTH_RATE_LIMIT_PER_IP": &rl.PerIP, "AUTH_RATE_LIMIT_PER_ACCOUNT": &rl.PerAccount} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return rl, fmt.Errorf("%s: expected a positive integer, got %q", key, v)
			}
			*dst = n
		}
	}
	return rl, nil
}

// validateCookieDomain accepts an empty value (host-only cookie) or a bare
// domain name such as ".example.com" or "example.com".
func validateCookieDomain(domain string) error {
	if domain == "" {
		return nil
	}
	name := strings.TrimPrefix(domain, ".")
	if name == "" || strings.ContainsAny(name, "/:@ \t") || !strings.Contains(name, ".") && name != "localhost" {
		return fmt.Errorf("invalid cookie domain %q: use a bare domain such as .example.com, or leave empty for a host-only cookie", domain)
	}
	return nil
}

// splitList parses a comma-separated environment value, dropping blanks.
func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// envFlag reads a boolean-style environment flag from any of the given keys.
func envFlag(keys ...string) bool {
	for _, key := range keys {
		switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}
