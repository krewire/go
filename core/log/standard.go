package log

import (
	"context"
	"fmt"
	"log/slog"
)

// Level identifies the structured logging severity level.
type Level int

const (
	// LevelDebug emits detailed diagnostic records.
	LevelDebug Level = Level(slog.LevelDebug)
	// LevelInfo emits standard operational lifecycle records.
	LevelInfo Level = Level(slog.LevelInfo)
	// LevelWarning emits recoverable anomalies and client warnings.
	LevelWarning Level = Level(slog.LevelWarn)
	// LevelError emits request or task failures.
	LevelError Level = Level(slog.LevelError)
	// LevelCritical emits severe faults requiring immediate operator attention.
	LevelCritical Level = Level(slog.LevelError + 4)
	// LevelPanic emits a fatal record before raising a panic.
	LevelPanic Level = Level(slog.LevelError + 8)
)

// String returns the canonical lowercase level name.
func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "debug"
	case LevelInfo:
		return "info"
	case LevelWarning:
		return "warning"
	case LevelError:
		return "error"
	case LevelCritical:
		return "critical"
	case LevelPanic:
		return "panic"
	default:
		return slog.Level(l).String()
	}
}

// Log defines the unified structured logging contract across Krewire modules
// and user applications.
type Log interface {
	Debug(msg string, attrs ...any)
	Info(msg string, attrs ...any)
	Warning(msg string, attrs ...any)
	Warn(msg string, attrs ...any)
	Error(msg string, attrs ...any)
	Critical(msg string, attrs ...any)
	Panic(msg string, attrs ...any)
	With(attrs ...any) Log
	WithContext(ctx context.Context) Log
	Slog() *slog.Logger
}

// StandardLogger adapts *slog.Logger to the unified Log contract.
type StandardLogger struct {
	logger *slog.Logger
	ctx    context.Context
}

// New wraps logger as a *StandardLogger. If logger is nil, slog.Default() is used.
func New(logger *slog.Logger) *StandardLogger {
	if logger == nil {
		logger = slog.Default()
	}
	return &StandardLogger{logger: logger}
}

// Default returns a *StandardLogger backed by slog.Default().
func Default() *StandardLogger {
	return New(slog.Default())
}

func (l *StandardLogger) base() *slog.Logger {
	if l == nil || l.logger == nil {
		return slog.Default()
	}
	return l.logger
}

func (l *StandardLogger) context() context.Context {
	if l != nil && l.ctx != nil {
		return l.ctx
	}
	return context.Background()
}

// Slog returns the underlying *slog.Logger.
func (l *StandardLogger) Slog() *slog.Logger {
	return l.base()
}

// With returns a child logger with additional structured attributes.
func (l *StandardLogger) With(attrs ...any) Log {
	return &StandardLogger{
		logger: l.base().With(attrs...),
		ctx:    l.context(),
	}
}

// WithContext returns a child logger enriched with correlation attributes from ctx.
func (l *StandardLogger) WithContext(ctx context.Context) Log {
	if ctx == nil {
		ctx = context.Background()
	}
	return &StandardLogger{
		logger: WithContext(l.base(), ctx),
		ctx:    ctx,
	}
}

// Debug logs a diagnostic message.
func (l *StandardLogger) Debug(msg string, attrs ...any) {
	l.base().DebugContext(l.context(), msg, attrs...)
}

// Info logs an informational lifecycle message.
func (l *StandardLogger) Info(msg string, attrs ...any) {
	l.base().InfoContext(l.context(), msg, attrs...)
}

// Warning logs a warning message.
func (l *StandardLogger) Warning(msg string, attrs ...any) {
	l.base().WarnContext(l.context(), msg, attrs...)
}

// Warn logs a warning message (alias for Warning).
func (l *StandardLogger) Warn(msg string, attrs ...any) {
	l.Warning(msg, attrs...)
}

// Error logs an error message.
func (l *StandardLogger) Error(msg string, attrs ...any) {
	l.base().ErrorContext(l.context(), msg, attrs...)
}

// Critical logs a high-severity fault with explicit critical severity metadata.
func (l *StandardLogger) Critical(msg string, attrs ...any) {
	all := make([]any, 0, len(attrs)+2)
	all = append(all, slog.String("severity", "critical"))
	all = append(all, attrs...)
	l.base().Log(l.context(), slog.Level(LevelCritical), msg, all...)
}

// Panic logs a panic record and raises a panic with msg.
func (l *StandardLogger) Panic(msg string, attrs ...any) {
	all := make([]any, 0, len(attrs)+2)
	all = append(all, slog.String("severity", "panic"))
	all = append(all, attrs...)
	l.base().Log(l.context(), slog.Level(LevelPanic), msg, all...)
	panic(fmt.Sprintf("log panic: %s", msg))
}

var _ Log = (*StandardLogger)(nil)
