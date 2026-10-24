package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/krewire/auth"
	"github.com/krewire/auth/pkg/identity"
	"github.com/krewire/auth/pkg/webauth"
)

func main() {
	fmt.Printf("Starting Krewire Enterprise Auth Server v%s...\n", auth.Version)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8088"
	}

	brand := os.Getenv("AUTH_BRAND")
	if brand == "" {
		brand = "Krewire ID"
	}

	defaultTenant := os.Getenv("DEFAULT_TENANT")
	if defaultTenant == "" {
		defaultTenant = "default"
	}

	// 1. Initialize Stores
	userStore := identity.NewMemoryUserStore()
	sessionStore := identity.NewMemorySessionStore()
	resetStore := identity.NewMemoryResetTokenStore()

	// 2. Initialize WebAuth Handler
	webHandler := webauth.NewHandler(webauth.Config{
		BrandName:       brand,
		DefaultTenantID: defaultTenant,
		UserStore:       userStore,
		SessionStore:    sessionStore,
		ResetTokenStore: resetStore,
		CookieName:      "krewire_session",
		CookieSecure:    false, // allow HTTP in dev; set secure in prod
		SessionDuration: 14 * 24 * time.Hour,
		LoginRedirect:   "/",
		EmailSender: func(toEmail, subject, body string) error {
			fmt.Printf("[Email Outbox] To: %s | Subject: %s\n%s\n", toEmail, subject, body)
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

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/login", http.StatusFound)
	})

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)

	go func() {
		fmt.Printf("Krewire Auth Server listening on http://0.0.0.0:%s\n", port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "Server failed: %v\n", err)
			os.Exit(1)
		}
	}()

	<-shutdown
	fmt.Println("\nShutting down Krewire Auth Server gracefully...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Shutdown error: %v\n", err)
	}

	fmt.Println("Krewire Auth Server stopped.")
}
