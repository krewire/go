// Package http provides the production HTTP kernel for pkg.krewire.com/go/app,
// composing pkg.krewire.com/go/web/router, pkg.krewire.com/go/security/http,
// pkg.krewire.com/go/app/kernel (hardened http.Server), and pkg.krewire.com/go/observability/telemetry.
package http

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"pkg.krewire.com/go/app/kernel"
	observe "pkg.krewire.com/go/observability/telemetry"
	sec "pkg.krewire.com/go/security/http"
	"pkg.krewire.com/go/web/router"
	web "pkg.krewire.com/go/web/server"
)

// Kernel owns the HTTP router, observability probes, and production middleware pipeline.
type Kernel struct {
	Router  *router.Router
	Health  *observe.Health
	Metrics *observe.Registry
	logger  *slog.Logger
}

// Options configures the HTTP Kernel.
type Options struct {
	AppName     string
	Environment string
	HealthPath  string
	ReadyPath   string
	MetricsPath string
	CORSOrigins []string
	// DisableCSRF disables the default CSRF middleware for API-only kernels.
	DisableCSRF bool
	Logger      *slog.Logger
}

// NewKernel constructs a production-hardened HTTP Kernel backed by Krewire Libraries.
func NewKernel(opts Options) *Kernel {
	r := router.New()
	health := observe.NewHealth()
	metrics := observe.NewRegistry()
	health.SetMetrics(metrics)
	reqCounter := metrics.Counter("http_requests_total", "Total HTTP requests served", observe.UnitCount)

	// 1. Panic recovery + Request ID + Structured Access Logging + Metrics
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			start := time.Now()
			reqID := req.Header.Get("X-Request-Id")
			if reqID == "" {
				reqID = newRequestID()
			}
			w.Header().Set("X-Request-Id", reqID)

			defer func() {
				if rec := recover(); rec != nil {
					if opts.Logger != nil {
						opts.Logger.Error("http panic recovered",
							"request_id", reqID,
							"panic", rec,
							"stack", string(debug.Stack()),
						)
					}
					JSONError(w, http.StatusInternalServerError, "internal server error")
				}
			}()

			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, req)
			reqCounter.Inc()

			if opts.Logger != nil {
				opts.Logger.Debug("http request",
					"request_id", reqID,
					"method", req.Method,
					"path", req.URL.Path,
					"status", sw.status,
					"duration_ms", time.Since(start).Milliseconds(),
				)
			}
		})
	})

	// 2. Security headers from pkg.krewire.com/go/security/http
	secMW := sec.SecurityHeaders()
	r.Use(func(next http.Handler) http.Handler { return secMW(next) })

	// 2b. Default CSRF protection for form/HTML routes (opt-out via DisableCSRF).
	if !opts.DisableCSRF {
		csrfMW := web.CSRF()
		r.Use(func(next http.Handler) http.Handler { return csrfMW(next) })
	}

	// 3. Optional CORS allowlist
	if len(opts.CORSOrigins) > 0 {
		allowed := make(map[string]struct{}, len(opts.CORSOrigins))
		for _, o := range opts.CORSOrigins {
			allowed[o] = struct{}{}
		}
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				origin := req.Header.Get("Origin")
				if origin != "" {
					if _, ok := allowed[origin]; ok {
						w.Header().Set("Access-Control-Allow-Origin", origin)
						w.Header().Set("Vary", "Origin")
						w.Header().Set("Access-Control-Allow-Credentials", "true")
						w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CSRF-Token, X-Request-Id")
						w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					}
				}
				if req.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				next.ServeHTTP(w, req)
			})
		})
	}

	// 4. Liveness (/healthz), Readiness (/readyz), and Metrics (/metrics)
	healthPath := opts.HealthPath
	if healthPath == "" {
		healthPath = "/healthz"
	}
	healthHandler := func(w http.ResponseWriter, _ *http.Request, _ router.Params) {
		JSON(w, http.StatusOK, map[string]string{
			"status": "ok",
			"app":    opts.AppName,
			"env":    opts.Environment,
		})
	}
	r.Get(healthPath, healthHandler)
	r.Head(healthPath, healthHandler)

	if opts.ReadyPath != "" {
		readyHandler := func(w http.ResponseWriter, req *http.Request, _ router.Params) {
			health.Handler(observe.ProbeReadiness).ServeHTTP(w, req)
		}
		r.Get(opts.ReadyPath, readyHandler)
		r.Head(opts.ReadyPath, readyHandler)
	}

	if opts.MetricsPath != "" {
		r.Get(opts.MetricsPath, func(w http.ResponseWriter, req *http.Request, _ router.Params) {
			observe.MetricsHandler(metrics).ServeHTTP(w, req)
		})
	}

	return &Kernel{
		Router:  r,
		Health:  health,
		Metrics: metrics,
		logger:  opts.Logger,
	}
}

// NewServer constructs a Slowloris-hardened *http.Server using pkg.krewire.com/go/app/kernel.
func (k *Kernel) NewServer(addr string) *http.Server {
	return app.NewHttpServer(k.Router, addr)
}

// JSON writes a JSON payload with status code.
func JSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// JSONError writes a standard JSON error envelope.
func JSONError(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]string{"error": message})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
