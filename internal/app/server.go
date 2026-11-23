package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/krewire/auth"
	"github.com/krewire/auth/internal/platform"
	"github.com/krewire/auth/pkg/audit"
	"github.com/krewire/auth/pkg/identity"
	"github.com/krewire/auth/pkg/middleware"
	"github.com/krewire/auth/pkg/state"
	"github.com/krewire/auth/pkg/webauth"
	"github.com/krewire/krewire/pkg/web"
)

// OpenStateStore returns the store for rate-limit counters, pending 2FA
// challenges and (without a database) password reset tokens, selected by
// cfg.StateStore. The SQL store reuses the identity database handle.
func OpenStateStore(logger Logger, cfg *Config, db *sql.DB) (state.Store, error) {
	switch cfg.StateStore {
	case "sql":
		if db == nil {
			return nil, fmt.Errorf("AUTH_STATE_STORE=sql requires AUTH_DATABASE_DSN")
		}
		s, err := state.NewSQL(db, cfg.Driver)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), DefaultMigrationTimeout)
		defer cancel()
		if err := s.Migrate(ctx); err != nil {
			return nil, err
		}
		if logger != nil {
			logger.Info("shared state store ready", "backend", "sql", "driver", cfg.Driver)
		}
		return s, nil
	case "redis":
		opts, err := state.ParseRedisURL(cfg.RedisURL)
		if err != nil {
			return nil, fmt.Errorf("AUTH_REDIS_URL: %w", err)
		}
		r := state.NewRedis(opts)
		ctx, cancel := context.WithTimeout(context.Background(), DefaultMigrationTimeout)
		defer cancel()
		if err := r.Ping(ctx); err != nil {
			return nil, err
		}
		if logger != nil {
			logger.Info("shared state store ready", "backend", "redis", "addr", opts.Addr, "tls", opts.TLS != nil)
		}
		return r, nil
	default:
		if logger != nil {
			logger.Warn("rate limits, 2FA challenges and reset tokens are kept in process memory; run a single replica or set AUTH_STATE_STORE=redis|sql")
		}
		return state.NewMemory(), nil
	}
}

// OpenStores initializes persistent stores and runs schema migrations.
func OpenStores(logger Logger, cfg *Config) (*sql.DB, identity.UserStore, identity.SessionStore, error) {
	if cfg.DSN == "" {
		if logger != nil {
			logger.Info("no AUTH_DATABASE_DSN configured; using in-memory stores")
		}
		return nil, identity.NewMemoryUserStore(), identity.NewMemorySessionStore(), nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultMigrationTimeout)
	defer cancel()

	db, err := platform.OpenDatabase(ctx, cfg.Driver, cfg.DSN)
	if err != nil {
		return nil, nil, nil, err
	}

	if err := identity.MigrateSQL(ctx, db, cfg.Driver); err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}

	users, err := identity.NewSQLUserStore(db, cfg.Driver)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}
	if cfg.MFAKey != nil {
		if err := users.SetSecretKey(cfg.MFAKey); err != nil {
			_ = db.Close()
			return nil, nil, nil, err
		}
		n, err := users.EncryptMFASecrets(ctx)
		if err != nil {
			_ = db.Close()
			return nil, nil, nil, err
		}
		if logger != nil {
			logger.Info("TOTP secrets encrypted at rest", "rewritten", n)
		}
	}
	sessions, err := identity.NewSQLSessionStore(db, cfg.Driver)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}
	if logger != nil {
		logger.Info("persistent stores ready", "driver", cfg.Driver)
	}
	return db, users, sessions, nil
}

// Run executes the auth server daemon.
func Run(ctx context.Context, args []string, logger Logger) error {
	logger.Info("starting auth server", "version", auth.Version)

	cfg, err := LoadConfig(logger)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	db, userStore, sessionStore, err := OpenStores(logger, cfg)
	if err != nil {
		return fmt.Errorf("open stores: %w", err)
	}
	if db != nil {
		defer db.Close()
	}

	// CLI mode for user administration
	if len(args) > 1 && args[1] == "user" {
		HandleUserCLI(args[2:], userStore)
		return nil
	}

	// Shared short-lived state: rate limits and 2FA challenges (and reset
	// tokens without a database). Replicas must share it
	// (AUTH_STATE_STORE=redis or sql).
	stateStore, err := OpenStateStore(logger, cfg, db)
	if err != nil {
		return fmt.Errorf("open state store: %w", err)
	}

	var resetStore identity.ResetTokenStore = identity.NewStateResetTokenStore(stateStore)
	var auditLedger audit.Ledger = audit.NewMemoryLedger()
	if db != nil {
		sqlReset, err := identity.NewSQLResetTokenStore(db, cfg.Driver)
		if err != nil {
			return fmt.Errorf("open reset store: %w", err)
		}
		resetStore = sqlReset

		sqlAudit, err := audit.NewSQLAuditLedger(db, cfg.Driver)
		if err != nil {
			return fmt.Errorf("open audit ledger: %w", err)
		}
		mCtx, mCancel := context.WithTimeout(ctx, DefaultMigrationTimeout)
		if err := sqlAudit.Migrate(mCtx); err != nil {
			mCancel()
			return fmt.Errorf("migrate audit ledger: %w", err)
		}
		mCancel()
		auditLedger = sqlAudit
	}

	// Bootstrap initial admin user if configured
	if cfg.AdminEmail != "" && cfg.AdminPassword != "" {
		bCtx, bCancel := context.WithTimeout(ctx, DefaultMigrationTimeout)
		_, err := userStore.GetUserByEmail(bCtx, cfg.AdminEmail)
		if errors.Is(err, identity.ErrUserNotFound) {
			hashed, err := identity.HashPassword(cfg.AdminPassword)
			if err != nil {
				logger.Error("failed to hash admin password", "error", err)
			} else {
				adminName := cfg.AdminName
				if adminName == "" {
					adminName = "Administrator"
				}
				adminUser := &identity.User{
					TenantID:     cfg.DefaultTenant,
					Email:        cfg.AdminEmail,
					Name:         adminName,
					PasswordHash: hashed,
					Roles:        []string{"superadmin", "org_admin", "developer"},
					Status:       "active",
				}
				if err := userStore.CreateUser(bCtx, adminUser); err != nil {
					logger.Error("failed to bootstrap admin user", "error", err)
				} else {
					logger.Info("bootstrapped initial admin user", "email", cfg.AdminEmail)
				}
			}
		}
		bCancel()
	}

	webHandler := webauth.NewHandler(webauth.Config{
		BrandName:          cfg.Brand,
		DefaultTenantID:    cfg.DefaultTenant,
		UserStore:          userStore,
		SessionStore:       sessionStore,
		ResetTokenStore:    resetStore,
		StateStore:         stateStore,
		CookieName:         DefaultSessionCookieName,
		CookieDomain:       cfg.CookieDomain,
		ClearCookieDomains: cfg.ClearCookieDomains,
		RateLimit:          cfg.RateLimit,
		DisableSignup:      !cfg.AllowSignup,
		SignupRoles:        cfg.SignupRoles,
		SessionDuration:    DefaultSessionDuration,
		LoginRedirect:      DefaultLoginRedirect,
		Audit:              auditLedger,
		ClientIPFrom:       middleware.ClientIP,
		SecureFrom:         middleware.IsSecure,
		Issuer:             cfg.PublicURL,
		ReturnToHosts:      cfg.ReturnToHosts,
		EmailSender: func(toEmail, subject, body string) error {
			logger.Info("email outbox: no mail transport configured; message not delivered",
				"to", toEmail, "subject", subject)
			logger.Debug("email outbox body", "to", toEmail, "body", body)
			return nil
		},
	})

	router := web.NewRouter()
	webHandler.RegisterRoutes(router)

	router.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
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
			if st, err := os.Stat(c); err == nil && st.IsDir() {
				landingDir = c
				break
			}
		}
	}
	if landingDir != "" {
		landingFS := http.FileServer(http.Dir(landingDir))
		router.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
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
		router.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			http.Redirect(w, r, DefaultLoginRedirect, http.StatusFound)
		})
	}

	handler := LogRequests(logger)(middleware.TrustProxy(cfg.TrustProxy)(router))

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler,
		ReadTimeout:  DefaultReadTimeout,
		WriteTimeout: DefaultWriteTimeout,
		IdleTimeout:  DefaultIdleTimeout,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("listening", "port", cfg.Port, "tls", cfg.HasTLS())
		if cfg.HasTLS() {
			serverErr <- srv.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
		} else {
			serverErr <- srv.ListenAndServe()
		}
	}()

	select {
	case <-stop:
		logger.Info("shutting down")
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("server error: %w", err)
		}
	}

	sCtx, sCancel := context.WithTimeout(context.Background(), DefaultShutdownTimeout)
	defer sCancel()
	return srv.Shutdown(sCtx)
}

// LogRequests emits one structured record per completed request.
func LogRequests(logger Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lrw := &LoggingResponseWriter{ResponseWriter: w, Status: http.StatusOK}
			next.ServeHTTP(lrw, r)
			if logger != nil {
				logger.Info("request", "method", r.Method, "path", r.URL.Path,
					"status", lrw.Status, "ip", middleware.ClientIP(r))
			}
		})
	}
}

// LoggingResponseWriter captures response status.
type LoggingResponseWriter struct {
	http.ResponseWriter
	Status      int
	WroteHeader bool
}

func (w *LoggingResponseWriter) WriteHeader(status int) {
	if w.WroteHeader {
		return
	}
	w.WroteHeader = true
	w.Status = status
	w.ResponseWriter.WriteHeader(status)
}

// HandleUserCLI manages users from the command line.
func HandleUserCLI(args []string, userStore identity.UserStore) {
	if len(args) == 0 {
		fmt.Println("Usage: krewire-auth-server user <list|create|set-password|delete> [flags]")
		os.Exit(1)
	}
	ctx := context.Background()
	switch args[0] {
	case "list":
		users, err := userStore.ListUsers(ctx, "", 100, 0)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Total users: %d\n", len(users))
		for _, u := range users {
			fmt.Printf("- ID: %s | Email: %s | Name: %s | Roles: %v | Status: %s | Created: %s\n",
				u.ID, u.Email, u.Name, u.Roles, u.Status, u.CreatedAt.Format(time.RFC3339))
		}
	case "create":
		fs := flag.NewFlagSet("create", flag.ExitOnError)
		email := fs.String("email", "", "User email")
		name := fs.String("name", "", "User display name")
		password := fs.String("password", "", "User password")
		rolesStr := fs.String("roles", "developer", "Comma-separated role names")
		tenant := fs.String("tenant", "default", "Tenant ID")
		_ = fs.Parse(args[1:])

		if *email == "" || *password == "" {
			fmt.Fprintln(os.Stderr, "Error: -email and -password are required")
			os.Exit(1)
		}
		hashed, err := identity.HashPassword(*password)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		roles := SplitList(*rolesStr)
		u := &identity.User{
			TenantID:     *tenant,
			Email:        *email,
			Name:         *name,
			PasswordHash: hashed,
			Roles:        roles,
			Status:       "active",
		}
		if err := userStore.CreateUser(ctx, u); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating user: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("User %s created successfully with ID %s\n", u.Email, u.ID)
	case "set-password":
		fs := flag.NewFlagSet("set-password", flag.ExitOnError)
		email := fs.String("email", "", "User email")
		password := fs.String("password", "", "New password")
		_ = fs.Parse(args[1:])

		if *email == "" || *password == "" {
			fmt.Fprintln(os.Stderr, "Error: -email and -password are required")
			os.Exit(1)
		}
		u, err := userStore.GetUserByEmail(ctx, *email)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		hashed, err := identity.HashPassword(*password)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if err := userStore.UpdatePassword(ctx, u.ID, hashed); err != nil {
			fmt.Fprintf(os.Stderr, "Error updating password: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Password updated successfully for user %s\n", *email)
	case "delete":
		fs := flag.NewFlagSet("delete", flag.ExitOnError)
		id := fs.String("id", "", "User ID to delete")
		email := fs.String("email", "", "User email to delete")
		_ = fs.Parse(args[1:])

		userID := *id
		if userID == "" && *email != "" {
			u, err := userStore.GetUserByEmail(ctx, *email)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error finding user: %v\n", err)
				os.Exit(1)
			}
			userID = u.ID
		}
		if userID == "" {
			fmt.Fprintln(os.Stderr, "Error: either -id or -email is required")
			os.Exit(1)
		}
		if err := userStore.DeleteUser(ctx, userID); err != nil {
			fmt.Fprintf(os.Stderr, "Error deleting user: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("User %s deleted successfully\n", userID)
	default:
		fmt.Fprintf(os.Stderr, "Unknown subcommand %q. Available: list, create, set-password, delete\n", args[0])
		os.Exit(1)
	}
	os.Exit(0)
}
