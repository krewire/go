// Package http provides the production HTTP kernel for pkg.krewire.com/go/app,
// composing pkg.krewire.com/go/web/router, pkg.krewire.com/go/security/http,
// pkg.krewire.com/go/app/kernel (hardened http.Server), and pkg.krewire.com/go/observability/telemetry.
package http

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync/atomic"
	"time"

	"pkg.krewire.com/go/app/kernel"
	"pkg.krewire.com/go/core/log"
	observe "pkg.krewire.com/go/observability/telemetry"
	sec "pkg.krewire.com/go/security/http"
	"pkg.krewire.com/go/web/router"
	web "pkg.krewire.com/go/web/server"
)

type errorHandlerHolder struct{ h ErrorHandler }

// Kernel owns the HTTP router, observability probes, centralized error handler,
// and production middleware pipeline.
type Kernel struct {
	Router  *router.Router
	Health  *observe.Health
	Metrics *observe.Registry
	logger  *slog.Logger
	errH    atomic.Pointer[errorHandlerHolder]
}

// Options configures the HTTP Kernel.
type Options struct {
	AppName       string
	Environment   string
	HealthPath    string
	ReadyPath     string
	MetricsPath   string
	CORSOrigins   []string
	Debug         bool
	LogDir        string
	PersistErrors bool
	ErrorHandler  ErrorHandler
	// DisableCSRF disables the default CSRF middleware for API-only kernels.
	DisableCSRF bool
	// TrustedProxies lists proxy CIDR ranges allowed to supply forwarding headers.
	TrustedProxies []string
	// EnableTrimStrings trims whitespace on query and URL-encoded form inputs.
	EnableTrimStrings bool
	// EnableMethodOverride enables _method / X-HTTP-Method-Override on POST requests.
	EnableMethodOverride bool
	Logger               *slog.Logger
}

// NewKernel constructs a production-hardened HTTP Kernel backed by Krewire Libraries.
func NewKernel(opts Options) *Kernel {
	r := router.New()
	health := observe.NewHealth()
	metrics := observe.NewRegistry()
	health.SetMetrics(metrics)
	reqCounter := metrics.Counter("http_requests_total", "Total HTTP requests served", observe.UnitCount)

	k := &Kernel{
		Router:  r,
		Health:  health,
		Metrics: metrics,
		logger:  opts.Logger,
	}
	var initialErrH ErrorHandler = opts.ErrorHandler
	if initialErrH == nil {
		initialErrH = &DefaultErrorHandler{
			AppName:       opts.AppName,
			Environment:   opts.Environment,
			LogDir:        opts.LogDir,
			Debug:         opts.Debug,
			PersistErrors: opts.PersistErrors,
			Logger:        opts.Logger,
		}
	}
	k.errH.Store(&errorHandlerHolder{h: initialErrH})

	// 1. Panic recovery + Request ID + Correlation Context + Structured Access Logging + Metrics
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			start := time.Now()
			reqID := req.Header.Get("X-Request-Id")
			if reqID == "" {
				reqID = newRequestID()
			}
			w.Header().Set("X-Request-Id", reqID)
			req = req.WithContext(log.WithCorrelation(req.Context(), reqID, ""))

			defer func() {
				if rec := recover(); rec != nil {
					var recErr error
					if e, ok := rec.(error); ok {
						recErr = e
					} else {
						recErr = fmt.Errorf("panic: %v", rec)
					}
					k.HandleError(w, req, http.StatusInternalServerError, recErr, string(debug.Stack()))
				}
			}()

			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, req)
			reqCounter.Inc()

			if opts.Logger != nil {
				durMS := time.Since(start).Milliseconds()
				attrs := []any{
					"request_id", reqID,
					"method", req.Method,
					"path", req.URL.Path,
					"status", sw.status,
					"duration_ms", durMS,
				}
				switch {
				case sw.status >= 500:
					opts.Logger.Error("http request", attrs...)
				case sw.status >= 400:
					opts.Logger.Warn("http request", attrs...)
				default:
					opts.Logger.Debug("http request", attrs...)
				}
			}
		})
	})

	// 1b. Optional trusted proxy resolution, string trimming, and method override
	if len(opts.TrustedProxies) > 0 {
		r.Use(web.TrustProxies(opts.TrustedProxies...))
	}
	if opts.EnableTrimStrings {
		r.Use(web.TrimStrings())
	}
	if opts.EnableMethodOverride {
		r.Use(web.MethodOverride())
	}

	// 2. Security headers from pkg.krewire.com/go/security/http
	secMW := sec.SecurityHeaders()
	r.Use(func(next http.Handler) http.Handler { return secMW(next) })

	// 2b. Default CSRF protection for form/HTML routes (opt-out via DisableCSRF).
	csrfMW := web.CSRF()
	if !opts.DisableCSRF {
		r.Use(func(next http.Handler) http.Handler { return csrfMW(next) })
	}

	// 2c. Pre-registered middleware aliases and groups for route/group composition.
	secRouterMW := router.Middleware(func(next http.Handler) http.Handler { return secMW(next) })
	trimMW := web.TrimStrings()
	overrideMW := web.MethodOverride()
	noStoreMW := web.NoStore()
	r.AliasMiddleware("security", secRouterMW)
	r.AliasMiddleware("csrf", csrfMW)
	r.AliasMiddleware("trim", trimMW)
	r.AliasMiddleware("method_override", overrideMW)
	r.AliasMiddleware("no_store", noStoreMW)
	r.MiddlewareGroup("web", secRouterMW, trimMW, overrideMW, csrfMW)
	r.MiddlewareGroup("api", secRouterMW, noStoreMW)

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

	r.NotFound = func(w http.ResponseWriter, req *http.Request, _ router.Params) {
		k.HandleError(w, req, http.StatusNotFound, errors.New("not found"), "")
	}
	r.MethodNotAllowed = func(w http.ResponseWriter, req *http.Request, _ router.Params) {
		k.HandleError(w, req, http.StatusMethodNotAllowed, errors.New("method not allowed"), "")
	}

	return k
}

// ErrorHandler returns the active centralized ErrorHandler.
func (k *Kernel) ErrorHandler() ErrorHandler {
	if holder := k.errH.Load(); holder != nil && holder.h != nil {
		return holder.h
	}
	return &DefaultErrorHandler{Logger: k.logger}
}

// SetErrorHandler replaces the active ErrorHandler at runtime or from a provider.
func (k *Kernel) SetErrorHandler(h ErrorHandler) {
	if h != nil {
		k.errH.Store(&errorHandlerHolder{h: h})
	}
}

// HandleError delegates error logging, persistence, and response rendering to
// the active ErrorHandler.
func (k *Kernel) HandleError(w http.ResponseWriter, r *http.Request, status int, err error, stack string) {
	k.ErrorHandler().Handle(w, r, status, err, stack)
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
