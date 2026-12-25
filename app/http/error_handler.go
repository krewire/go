package http

import (
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"time"

	observe "pkg.krewire.com/go/observability/telemetry"
	"pkg.krewire.com/go/ui/styles"
)

// ErrorHandler renders and logs HTTP errors and recovered panics.
type ErrorHandler interface {
	Handle(w http.ResponseWriter, r *http.Request, status int, err error, stack string)
}

// ErrorReport captures structured details for a logged HTTP error or panic.
type ErrorReport struct {
	LogID     string `json:"log_id"`
	RequestID string `json:"request_id,omitempty"`
	Status    int    `json:"status"`
	Type      string `json:"type,omitempty"`
	Message   string `json:"error"`
	Method    string `json:"method,omitempty"`
	Path      string `json:"path,omitempty"`
	Timestamp string `json:"timestamp"`
	Stack     string `json:"stack,omitempty"`
	Debug     bool   `json:"-"`
}

// DefaultErrorHandler logs structured records, persists 5xx/panic details to
// data/logs/krewire_<timestamp>_<log_id>.log, and returns debug-aware JSON or
// HTML responses.
type DefaultErrorHandler struct {
	AppName       string
	Environment   string
	LogDir        string
	Debug         bool
	PersistErrors bool
	Logger        *slog.Logger
}

// Handle logs err, persists server errors to LogDir when enabled, and writes a
// content-negotiated response honoring Debug mode.
func (h *DefaultErrorHandler) Handle(w http.ResponseWriter, r *http.Request, status int, err error, stack string) {
	if status < 400 {
		status = http.StatusInternalServerError
	}
	logID := observe.NewLogID()
	reqID := w.Header().Get("X-Request-Id")
	if reqID == "" && r != nil {
		reqID = r.Header.Get("X-Request-Id")
	}
	method, path := "", ""
	if r != nil {
		method = r.Method
		path = r.URL.Path
	}

	rawMsg := http.StatusText(status)
	errType := ""
	if err != nil {
		rawMsg = err.Error()
		errType = fmt.Sprintf("%T", err)
	}
	redactedMsg := observe.RedactString(rawMsg)
	redactedStack := ""
	if stack != "" {
		redactedStack = observe.RedactString(stack)
	}

	logger := h.Logger
	if logger == nil {
		logger = slog.Default()
	}
	attrs := []any{
		"log_id", logID,
		"request_id", reqID,
		"status", status,
		"method", method,
		"path", path,
		"error", redactedMsg,
	}
	if errType != "" {
		attrs = append(attrs, "error_type", errType)
	}
	if redactedStack != "" {
		attrs = append(attrs, "stack", redactedStack)
	}
	if status >= 500 {
		logger.Error("http error", attrs...)
		if h.PersistErrors {
			fileAttrs := map[string]any{
				"status":     status,
				"method":     method,
				"path":       path,
				"request_id": reqID,
				"env":        h.Environment,
			}
			if errType != "" {
				fileAttrs["error_type"] = errType
			}
			if redactedStack != "" {
				fileAttrs["stack"] = redactedStack
			}
			_, _ = observe.WriteLogFile(h.LogDir, logID, h.AppName, "ERROR", redactedMsg, fileAttrs)
		}
	} else {
		logger.Warn("http client error", attrs...)
	}

	publicMsg := redactedMsg
	if status >= 500 && !h.Debug {
		publicMsg = "internal server error"
	}

	report := ErrorReport{
		LogID:     logID,
		RequestID: reqID,
		Status:    status,
		Type:      errType,
		Message:   publicMsg,
		Method:    method,
		Path:      path,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Debug:     h.Debug,
	}
	if h.Debug {
		report.Stack = redactedStack
	}

	w.Header().Set("X-Error-Id", logID)
	if reqID != "" {
		w.Header().Set("X-Request-Id", reqID)
	}
	if prefersHTML(r) {
		writeHTMLError(w, report)
		return
	}
	JSON(w, status, report)
}

func prefersHTML(r *http.Request) bool {
	if r == nil {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasSuffix(r.URL.Path, ".json") {
		return false
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "text/html") && !strings.Contains(accept, "application/json")
}

func writeHTMLError(w http.ResponseWriter, rep ErrorReport) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(rep.Status)

	title := html.EscapeString(fmt.Sprintf("%d %s", rep.Status, http.StatusText(rep.Status)))
	msg := html.EscapeString(rep.Message)
	logID := html.EscapeString(rep.LogID)

	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html lang=\"en\"><head><meta charset=\"utf-8\">")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">")
	b.WriteString("<title>" + title + "</title>")
	b.WriteString("<style>" + styles.StatusPageCSS + "</style></head><body><main class=\"card\" role=\"main\">")
	b.WriteString("<span class=\"badge\">HTTP " + html.EscapeString(fmt.Sprintf("%d", rep.Status)) + "</span>")
	b.WriteString("<h1>" + title + "</h1>")
	b.WriteString("<p class=\"detail\">" + msg + "</p>")
	b.WriteString("<p class=\"meta\">Error ID: <code>" + logID + "</code></p>")
	if rep.Debug {
		b.WriteString("<section class=\"detail\"><h2>Diagnostic Details</h2><dl>")
		if rep.Type != "" {
			b.WriteString("<dt>Type</dt><dd><code>" + html.EscapeString(rep.Type) + "</code></dd>")
		}
		if rep.Method != "" || rep.Path != "" {
			b.WriteString("<dt>Request</dt><dd><code>" + html.EscapeString(rep.Method+" "+rep.Path) + "</code></dd>")
		}
		if rep.RequestID != "" {
			b.WriteString("<dt>Request ID</dt><dd><code>" + html.EscapeString(rep.RequestID) + "</code></dd>")
		}
		b.WriteString("<dt>Timestamp</dt><dd><code>" + html.EscapeString(rep.Timestamp) + "</code></dd>")
		b.WriteString("</dl>")
		if rep.Stack != "" {
			b.WriteString("<pre>" + html.EscapeString(rep.Stack) + "</pre>")
		}
		b.WriteString("</section>")
	}
	b.WriteString("<div class=\"actions\"><a class=\"btn btn-primary\" href=\"/\">Back to Home</a></div>")
	b.WriteString("</main></body></html>")
	_, _ = w.Write([]byte(b.String()))
}
