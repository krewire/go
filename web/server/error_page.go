package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	validation "pkg.krewire.com/go/security/validation"
	"pkg.krewire.com/go/ui/styles"
)

var (
	errorLogDirMu sync.RWMutex
	errorLogDir   string
)

// SetErrorLogDir sets the directory where server error logs are persisted as
// krewire_<timestamp>_<LogID>.log files. Passing an empty string clears any
// override and falls back to KREWIRE_LOG_DIR.
func SetErrorLogDir(dir string) {
	errorLogDirMu.Lock()
	errorLogDir = strings.TrimSpace(dir)
	errorLogDirMu.Unlock()
}

func resolveErrorLogDir() string {
	errorLogDirMu.RLock()
	dir := errorLogDir
	errorLogDirMu.RUnlock()
	if dir != "" {
		return dir
	}
	if env := strings.TrimSpace(os.Getenv("KREWIRE_LOG_DIR")); env != "" {
		return env
	}
	return ""
}

func newLogID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func ensureLogID(r *http.Request) string {
	if r != nil {
		if reqID := strings.TrimSpace(GetRequestID(r)); reqID != "" {
			return reqID
		}
	}
	return newLogID()
}

func wantsHTMLError(r *http.Request) bool {
	if r == nil {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "text/html")
}

// ErrorFor maps err to an HTTP response with content negotiation: browser
// requests (Accept: text/html) receive a user-friendly HTML error page with a
// LogID reference, while API clients receive structured JSON. When KREWIRE_LOG_DIR
// or SetErrorLogDir is configured, the event is also persisted to
// krewire_<timestamp>_<LogID>.log.
func ErrorFor(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	status, code, message, details := classifyError(err)
	logID := ensureLogID(r)

	method, path := "", ""
	if r != nil {
		method = r.Method
		path = r.URL.Path
	}

	slog.Default().Error("http error",
		slog.String("log_id", logID),
		slog.Int("status", status),
		slog.String("code", code),
		slog.String("message", message),
		slog.String("method", method),
		slog.String("path", path),
	)
	writeServerLogFile(resolveErrorLogDir(), logID, "ERROR", status, code, message, method, path, "")

	if wantsHTMLError(r) {
		renderHTMLErrorPage(w, status, code, message, logID)
		return
	}
	writeErrorWithLogID(w, status, code, message, logID, details)
}

func classifyError(err error) (status int, code, message string, details any) {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.Status, he.Code, he.Message, he.Details
	}
	var ve *validation.ValidationError
	if errors.As(err, &ve) {
		return http.StatusBadRequest, "validation_error", ve.Error(), ve.Fields
	}
	return http.StatusInternalServerError, "internal_error", "internal server error", nil
}

func friendlyErrorMeta(status int, code, message string) (title, hint string) {
	switch status {
	case http.StatusBadRequest:
		return "Bad Request", "Please check your input and try again."
	case http.StatusUnauthorized:
		return "Authentication Required", "Please sign in to continue."
	case http.StatusForbidden:
		if strings.Contains(strings.ToLower(message), "csrf") || code == "forbidden" && strings.Contains(strings.ToLower(message), "token") {
			return "Security Check Failed", "Your form session expired or could not be verified. Reload the page and submit again."
		}
		return "Access Denied", "You do not have permission to access this resource."
	case http.StatusNotFound:
		return "Page Not Found", "The page you requested could not be found."
	case http.StatusTooManyRequests:
		return "Too Many Requests", "You have made too many requests in a short time. Please wait a moment and retry."
	default:
		if status >= 500 {
			return "Something Went Wrong", "An unexpected server error occurred. Share the Log ID below with an administrator if the problem persists."
		}
		return http.StatusText(status), message
	}
}

func renderHTMLErrorPage(w http.ResponseWriter, status int, code, message, logID string) {
	title, hint := friendlyErrorMeta(status, code, message)
	if title == "" {
		title = "Request Error"
	}
	safeTitle := html.EscapeString(title)
	safeMsg := html.EscapeString(message)
	safeHint := html.EscapeString(hint)
	safeLogID := html.EscapeString(logID)

	w.Header().Set("Content-Type", MimeHTML)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)

	_, _ = fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%d — %s | Krewire</title>
<style>%s</style>
</head>
<body>
  <main class="card" role="main">
    <span class="badge">HTTP %d</span>
    <h1>%s</h1>
    <p>%s</p>
    <div class="detail">%s</div>
    <div class="meta">Log ID: %s</div>
    <div class="actions">
      <a class="btn btn-primary" href="/">Back to Home</a>
      <a class="btn" href="">Reload</a>
    </div>
  </main>
</body>
</html>`, status, safeTitle, styles.StatusPageCSS, status, safeTitle, safeHint, safeMsg, safeLogID)
}

func sanitizeLogToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func writeServerLogFile(dir, logID, level string, status int, code, message, method, path, stack string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return
	}
	now := time.Now().UTC()
	filename := fmt.Sprintf("krewire_%s_%s.log", now.Format("20060102T150405Z"), sanitizeLogToken(strings.TrimPrefix(logID, "log_")))
	fullPath := filepath.Join(dir, filename)

	var sb strings.Builder
	fmt.Fprintf(&sb, "timestamp=%s\nlog_id=%s\nlevel=%s\nstatus=%d\ncode=%s\nmethod=%s\npath=%s\nmessage=%s\n",
		now.Format(time.RFC3339Nano), logID, level, status, code, method, path, message)
	if stack != "" {
		fmt.Fprintf(&sb, "stack:\n%s\n", stack)
	}
	_ = os.WriteFile(fullPath, []byte(sb.String()), 0o640)
}
