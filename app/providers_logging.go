package app

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"pkg.krewire.com/go/app/config"
	kernel "pkg.krewire.com/go/app/http"
	"pkg.krewire.com/go/core/log"
	observe "pkg.krewire.com/go/observability/telemetry"
)

// ErrorHandler renders and logs HTTP errors and recovered panics.
type ErrorHandler = kernel.ErrorHandler

// ErrorReport captures structured details for a logged HTTP error or panic.
type ErrorReport = kernel.ErrorReport

// DefaultErrorHandler is the built-in debug-aware HTTP error handler.
type DefaultErrorHandler = kernel.DefaultErrorHandler

// LoggingServiceProvider binds structured logging, log directory settings, and
// centralized debug-aware error handling into the Application container.
type LoggingServiceProvider struct {
	Handler ErrorHandler
}

// Name returns the provider identifier.
func (LoggingServiceProvider) Name() string { return "logging" }

// Register binds logger, log_dir, and error_handler into app's container.
func (p LoggingServiceProvider) Register(a *Application) error {
	a.container.Bind("log_dir", a.cfg.LogDir)
	a.container.Bind("logger", a.logger)
	if p.Handler != nil {
		a.SetErrorHandler(p.Handler)
	} else {
		a.container.Bind("error_handler", a.ErrorHandler())
	}
	return nil
}

// Boot logs application readiness configuration when debug logging is active.
func (LoggingServiceProvider) Boot(_ context.Context, a *Application) error {
	a.logger.Debug("logging provider booted",
		"app", a.cfg.Name,
		"env", a.cfg.Environment,
		"debug", a.cfg.Debug,
		"log_dir", a.cfg.LogDir,
		"log_level", a.cfg.LogLevel,
		"log_format", a.cfg.LogFormat,
		"persist_errors", a.cfg.PersistErrorFiles(),
	)
	return nil
}

func buildAppLogger(cfg config.Config) *slog.Logger {
	level := parseSlogLevel(cfg.LogLevel, cfg.Debug)
	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: cfg.Debug,
	}
	if strings.EqualFold(cfg.LogFormat, "json") {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

func parseSlogLevel(raw string, debug bool) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	case "info":
		return slog.LevelInfo
	default:
		if debug {
			return slog.LevelDebug
		}
		return slog.LevelInfo
	}
}

// ErrorHandler returns the active centralized HTTP ErrorHandler.
func (a *Application) ErrorHandler() ErrorHandler {
	return a.kernel.ErrorHandler()
}

// SetErrorHandler replaces the active centralized HTTP ErrorHandler and updates
// the DI container binding.
func (a *Application) SetErrorHandler(h ErrorHandler) *Application {
	if h != nil {
		a.kernel.SetErrorHandler(h)
		a.container.Bind("error_handler", h)
	}
	return a
}

// HandleError delegates HTTP error logging, persistence, and response rendering
// to the active ErrorHandler.
func (a *Application) HandleError(w http.ResponseWriter, r *http.Request, status int, err error) {
	a.kernel.HandleError(w, r, status, err, "")
}

// ReportError logs an application error with correlation IDs and persists a
// structured entry under data/logs/ when file persistence is enabled.
func (a *Application) ReportError(ctx context.Context, msg string, err error, attrs ...any) string {
	logID := observe.NewLogID()
	logger := log.WithContext(a.logger, ctx)
	all := make([]any, 0, len(attrs)+4)
	all = append(all, "log_id", logID)
	if err != nil {
		all = append(all, "error", observe.RedactString(err.Error()))
	}
	all = append(all, attrs...)
	logger.Error(msg, all...)

	if a.cfg.PersistErrorFiles() {
		fileAttrs := make(map[string]any, len(attrs)/2+2)
		fileAttrs["env"] = a.cfg.Environment
		if reqID, trcID := log.CorrelationFrom(ctx); reqID != "" || trcID != "" {
			if reqID != "" {
				fileAttrs["request_id"] = reqID
			}
			if trcID != "" {
				fileAttrs["trace_id"] = trcID
			}
		}
		for i := 0; i+1 < len(attrs); i += 2 {
			if k, ok := attrs[i].(string); ok {
				fileAttrs[k] = attrs[i+1]
			}
		}
		body := msg
		if err != nil {
			body = msg + ": " + err.Error()
		}
		_, _ = observe.WriteLogFile(a.cfg.LogDir, logID, a.cfg.Name, "ERROR", body, fileAttrs)
	}
	return logID
}
