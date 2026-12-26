package sec

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultHoneypotField is the hidden form/JSON trap field checked by Honeypot.
	DefaultHoneypotField = "website_url"
	// DefaultHoneypotTimestampField is the form/JSON field carrying render time.
	DefaultHoneypotTimestampField = "form_rendered_at"
	maxJSONHoneypotBytes          = 1 << 20 // 1 MiB safety cap
)

// HoneypotOptions configures the Honeypot anti-spam middleware.
type HoneypotOptions struct {
	// FieldName is the hidden trap input that must remain empty.
	// Defaults to DefaultHoneypotField ("website_url").
	FieldName string
	// TimestampField holds the render timestamp produced by HoneypotTimestamp.
	// Defaults to DefaultHoneypotTimestampField ("form_rendered_at").
	TimestampField string
	// MinSubmitTime rejects submissions arriving sooner than this duration after
	// TimestampField. Disabled when <= 0.
	MinSubmitTime time.Duration
	// Secret optionally HMAC-signs and verifies TimestampField values.
	Secret []byte
	// Action selects BotActionBlock (default), BotActionLog, or BotActionSilent.
	Action BotAction
	// BlockStatus is the HTTP status returned when Action is BotActionBlock.
	// Defaults to http.StatusForbidden (403).
	BlockStatus int
	// Methods restricts inspection to these HTTP methods.
	// Defaults to POST, PUT, PATCH, DELETE.
	Methods []string
	// Logger receives structured honeypot trigger logs. Defaults to slog.Default().
	Logger *slog.Logger
	// KeyFunc extracts the client IP/identifier for logging.
	KeyFunc func(*http.Request) string
	// OnDetect is invoked whenever a honeypot trap triggers.
	OnDetect func(*http.Request, BotEvent)
}

// HoneypotOption configures HoneypotOptions.
type HoneypotOption func(*HoneypotOptions)

// WithHoneypotField sets the hidden trap field name.
func WithHoneypotField(name string) HoneypotOption {
	return func(o *HoneypotOptions) { o.FieldName = name }
}

// WithHoneypotTimestamp enables minimum submit time enforcement using field.
func WithHoneypotTimestamp(field string, minDuration time.Duration) HoneypotOption {
	return func(o *HoneypotOptions) {
		if field != "" {
			o.TimestampField = field
		}
		o.MinSubmitTime = minDuration
	}
}

// WithHoneypotSecret sets an HMAC secret to sign and verify honeypot timestamps.
func WithHoneypotSecret(secret []byte) HoneypotOption {
	return func(o *HoneypotOptions) { o.Secret = append([]byte(nil), secret...) }
}

// WithHoneypotAction sets how honeypot triggers are handled: BotActionBlock,
// BotActionLog, or BotActionSilent.
func WithHoneypotAction(action BotAction) HoneypotOption {
	return func(o *HoneypotOptions) { o.Action = action }
}

// WithHoneypotStatus sets the HTTP status returned in BotActionBlock mode.
func WithHoneypotStatus(code int) HoneypotOption {
	return func(o *HoneypotOptions) { o.BlockStatus = code }
}

// WithHoneypotMethods restricts honeypot inspection to the given HTTP methods.
func WithHoneypotMethods(methods ...string) HoneypotOption {
	return func(o *HoneypotOptions) { o.Methods = append([]string(nil), methods...) }
}

// WithHoneypotLogger sets the structured logger used to record honeypot triggers.
func WithHoneypotLogger(logger *slog.Logger) HoneypotOption {
	return func(o *HoneypotOptions) { o.Logger = logger }
}

// WithHoneypotKeyFunc sets the client IP/key extractor for honeypot events.
func WithHoneypotKeyFunc(fn func(*http.Request) string) HoneypotOption {
	return func(o *HoneypotOptions) { o.KeyFunc = fn }
}

// WithHoneypotOnDetect registers a callback invoked when a honeypot triggers.
func WithHoneypotOnDetect(fn func(*http.Request, BotEvent)) HoneypotOption {
	return func(o *HoneypotOptions) { o.OnDetect = fn }
}

// HoneypotTimestamp generates a timestamp value suitable for embedding in a
// hidden form field. When secret is non-empty, an HMAC-SHA256 signature is
// appended so clients cannot tamper with the value.
func HoneypotTimestamp(secret []byte) string {
	ts := strconv.FormatInt(time.Now().UTC().UnixNano(), 10)
	if len(secret) == 0 {
		return ts
	}
	return ts + "." + signHoneypotTS(ts, secret)
}

func signHoneypotTS(ts string, secret []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(ts))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyHoneypotTS(raw string, secret []byte) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	tsStr := raw
	if len(secret) > 0 {
		parts := strings.SplitN(raw, ".", 2)
		if len(parts) != 2 {
			return time.Time{}, false
		}
		tsStr = parts[0]
		expected := signHoneypotTS(tsStr, secret)
		if !hmac.Equal([]byte(parts[1]), []byte(expected)) {
			return time.Time{}, false
		}
	}
	ns, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(0, ns).UTC(), true
}

// Honeypot returns HTTP middleware that detects automated form submissions
// using a hidden trap field and an optional minimum submit duration.
func Honeypot(opts ...HoneypotOption) Middleware {
	cfg := HoneypotOptions{
		FieldName:      DefaultHoneypotField,
		TimestampField: DefaultHoneypotTimestampField,
		Action:         BotActionBlock,
		BlockStatus:    http.StatusForbidden,
		Methods:        []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
		KeyFunc:        defaultKeyFunc,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.FieldName == "" {
		cfg.FieldName = DefaultHoneypotField
	}
	if cfg.TimestampField == "" {
		cfg.TimestampField = DefaultHoneypotTimestampField
	}
	if cfg.Action == "" {
		cfg.Action = BotActionBlock
	}
	if cfg.BlockStatus <= 0 {
		cfg.BlockStatus = http.StatusForbidden
	}
	if cfg.KeyFunc == nil {
		cfg.KeyFunc = defaultKeyFunc
	}

	methodSet := make(map[string]bool, len(cfg.Methods))
	for _, m := range cfg.Methods {
		methodSet[strings.ToUpper(strings.TrimSpace(m))] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !methodSet[strings.ToUpper(r.Method)] {
				next.ServeHTTP(w, r)
				return
			}

			fields := extractHoneypotFields(r, cfg.FieldName, cfg.TimestampField)
			reason := ""

			if val := strings.TrimSpace(fields[cfg.FieldName]); val != "" {
				reason = "honeypot-field:" + cfg.FieldName
			} else if cfg.MinSubmitTime > 0 {
				rawTS := strings.TrimSpace(fields[cfg.TimestampField])
				if rawTS != "" {
					renderedAt, ok := verifyHoneypotTS(rawTS, cfg.Secret)
					if !ok {
						reason = "honeypot-timestamp-invalid"
					} else if time.Since(renderedAt) < cfg.MinSubmitTime {
						reason = "honeypot-too-fast"
					}
				}
			}

			if reason == "" {
				next.ServeHTTP(w, r)
				return
			}

			ev := BotEvent{
				Reason:    reason,
				Score:     100,
				Action:    cfg.Action,
				IP:        cfg.KeyFunc(r),
				Method:    r.Method,
				Path:      r.URL.Path,
				UserAgent: r.UserAgent(),
				Timestamp: time.Now().UTC(),
			}

			logBotEvent(cfg.Logger, "honeypot triggered", ev)
			if cfg.OnDetect != nil {
				cfg.OnDetect(r, ev)
			}

			switch cfg.Action {
			case BotActionLog:
				ctx := context.WithValue(r.Context(), botEventCtxKey{}, ev)
				next.ServeHTTP(w, r.WithContext(ctx))
			case BotActionSilent:
				w.WriteHeader(http.StatusOK)
				return
			default: // BotActionBlock
				http.Error(w, http.StatusText(cfg.BlockStatus), cfg.BlockStatus)
				return
			}
		})
	}
}

func extractHoneypotFields(r *http.Request, fieldName, tsField string) map[string]string {
	out := make(map[string]string, 2)
	ct := strings.ToLower(r.Header.Get("Content-Type"))

	switch {
	case strings.Contains(ct, "application/json"):
		if r.Body == nil || r.ContentLength > maxJSONHoneypotBytes {
			return out
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxJSONHoneypotBytes+1))
		if err != nil {
			return out
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if len(raw) > maxJSONHoneypotBytes {
			return out
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			if v, ok := m[fieldName]; ok && v != nil {
				if s, ok := v.(string); ok {
					out[fieldName] = s
				} else {
					out[fieldName] = "non-empty"
				}
			}
			if v, ok := m[tsField]; ok {
				if s, ok := v.(string); ok {
					out[tsField] = s
				}
			}
		}
	case strings.Contains(ct, "multipart/form-data"):
		if err := r.ParseMultipartForm(maxJSONHoneypotBytes); err == nil {
			out[fieldName] = r.FormValue(fieldName)
			out[tsField] = r.FormValue(tsField)
		}
	default:
		if err := r.ParseForm(); err == nil {
			out[fieldName] = r.PostFormValue(fieldName)
			out[tsField] = r.PostFormValue(tsField)
		}
	}
	return out
}
