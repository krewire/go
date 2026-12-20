// Package log configures the process-wide structured logger and renders
// errors into it.
package log

import (
	"context"
	"log/slog"
	"os"

	"pkg.krewire.com/go/core/env"
	"pkg.krewire.com/go/core/errors"
)

// Setup returns the process logger for env/debug, writing to stderr:
//
//   - debug on:        Debug level with source references
//   - env production:  JSON records at Info level
//   - otherwise:       text records at Info level
func Setup(e env.Env, debug bool) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	if debug {
		opts = &slog.HandlerOptions{Level: slog.LevelDebug, AddSource: true}
	}
	if e == env.EnvProduction {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

// DefaultSource is the canonical source identifier for Go/Krewire services.
const DefaultSource = "go"

// AttrSource is the structured log attribute key for multi-runtime logging (KWN-NDV-014, KWN-LVR-014).
const AttrSource = "source"

// WithSource decorates the logger with a source marker attribute (e.g. "go", "js", "laravel").
func WithSource(l *slog.Logger, source string) *slog.Logger {
	if l == nil {
		l = slog.Default()
	}
	if source == "" {
		source = DefaultSource
	}
	return l.With(slog.String(AttrSource, source))
}

// SourceTag returns a formatted console tag like "[go]" for human-readable logs.
func SourceTag(source string) string {
	if source == "" {
		source = DefaultSource
	}
	return "[" + source + "]"
}

// Install makes Setup's logger the process default and returns it.
func Install(e env.Env, debug bool) *slog.Logger {
	l := Setup(e, debug)
	slog.SetDefault(l)
	return l
}

// ErrAttrs converts the diagnostic attributes attached to err into slog
// attributes so structured context travels from the error into log records
// (KWL-P8W2N KWL-ERRV-008).
func ErrAttrs(err error) []slog.Attr {
	as := errs.AttrsOf(err)
	out := make([]slog.Attr, 0, len(as)+1)
	for _, a := range as {
		out = append(out, slog.Any(a.Key, a.Value))
	}
	return out
}

// LogError logs msg at Error level with the error's message plus any attached
// attrs and nearest hint as structured fields.
func LogError(l *slog.Logger, msg string, err error) {
	if l == nil {
		l = slog.Default()
	}
	if err == nil {
		l.Log(context.Background(), slog.LevelError, msg)
		return
	}
	attrs := append(ErrAttrs(err), slog.String("error", err.Error()))
	if hint := errs.HintOf(err); hint != "" {
		attrs = append(attrs, slog.String("hint", hint))
	}
	l.LogAttrs(context.Background(), slog.LevelError, msg, attrs...)
}
