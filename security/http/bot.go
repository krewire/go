package sec

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// BotAction controls how BotDetector and Honeypot respond when automated
// traffic is detected.
type BotAction string

const (
	// BotActionLog records the detection event and allows the request to proceed.
	// Handlers can inspect the event via BotEventFrom(r.Context()).
	BotActionLog BotAction = "log"

	// BotActionBlock records the detection event and rejects the request with
	// the configured HTTP status code (default 403 Forbidden).
	BotActionBlock BotAction = "block"

	// BotActionSilent records the detection event and returns a synthetic 200 OK
	// response without invoking downstream handlers (decoy response for honeypots).
	BotActionSilent BotAction = "silent"
)

// BotEvent describes a detected bot or honeypot trigger.
type BotEvent struct {
	Reason    string    `json:"reason"`
	Score     int       `json:"score"`
	Action    BotAction `json:"action"`
	IP        string    `json:"ip"`
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	UserAgent string    `json:"user_agent"`
	Timestamp time.Time `json:"timestamp"`
}

type botEventCtxKey struct{}

// BotEventFrom returns the BotEvent attached to ctx by BotDetector or Honeypot
// when the request was allowed through in BotActionLog mode.
func BotEventFrom(ctx context.Context) (BotEvent, bool) {
	if ctx == nil {
		return BotEvent{}, false
	}
	ev, ok := ctx.Value(botEventCtxKey{}).(BotEvent)
	return ev, ok
}

// DefaultBotUserAgents lists common automated HTTP clients, scrapers, and
// security scanners matched case-insensitively as substrings of User-Agent.
var DefaultBotUserAgents = []string{
	"curl/",
	"wget/",
	"python-requests",
	"go-http-client",
	"scrapy",
	"sqlmap",
	"nikto",
	"nmap",
	"masscan",
	"zgrab",
	"dirbuster",
	"gobuster",
	"phantomjs",
	"headlesschrome",
	"selenium",
	"playwright",
	"puppeteer",
	"ahrefsbot",
	"semrushbot",
	"mj12bot",
	"dotbot",
	"bytespider",
	"gptbot",
	"claudebot",
	"ccbot",
}

// BotOptions configures the BotDetector middleware.
type BotOptions struct {
	// Action chooses how to handle detected bots: BotActionLog (log and allow)
	// or BotActionBlock (log and reject). Defaults to BotActionLog.
	Action BotAction
	// BlockStatus is the HTTP status returned when Action is BotActionBlock.
	// Defaults to http.StatusForbidden (403).
	BlockStatus int
	// Threshold is the minimum score needed to trigger detection. Defaults to 100.
	Threshold int
	// BlockedUserAgents lists substrings matched case-insensitively against User-Agent.
	BlockedUserAgents []string
	// AllowedUserAgents lists substrings that bypass detection when matched.
	AllowedUserAgents []string
	// TrapPaths lists URL path prefixes (e.g. "/.env", "/wp-admin") that immediately
	// flag the requester as a bot.
	TrapPaths []string
	// SkipPaths lists URL path prefixes (e.g. "/healthz") excluded from bot checks.
	SkipPaths []string
	// FlagMissingUA scores requests with an empty User-Agent header.
	FlagMissingUA bool
	// Logger receives structured detection logs. Defaults to slog.Default().
	Logger *slog.Logger
	// KeyFunc extracts the client IP/identifier for logging. Defaults to RemoteAddr host.
	KeyFunc func(*http.Request) string
	// OnDetect is called whenever a bot is detected (before allowing or blocking).
	OnDetect func(*http.Request, BotEvent)
	// CustomDetector lets callers add custom signals returning (score, reason).
	CustomDetector func(*http.Request) (int, string)
}

// BotOption configures BotOptions.
type BotOption func(*BotOptions)

// WithBotAction sets whether detected bots are logged and allowed (BotActionLog)
// or rejected (BotActionBlock).
func WithBotAction(action BotAction) BotOption {
	return func(o *BotOptions) { o.Action = action }
}

// WithBotBlockStatus sets the HTTP status returned in BotActionBlock mode.
func WithBotBlockStatus(code int) BotOption {
	return func(o *BotOptions) { o.BlockStatus = code }
}

// WithBotThreshold sets the minimum detection score required to trigger Action.
func WithBotThreshold(score int) BotOption {
	return func(o *BotOptions) { o.Threshold = score }
}

// WithBotUserAgents replaces the blocked User-Agent substring list.
func WithBotUserAgents(agents ...string) BotOption {
	return func(o *BotOptions) { o.BlockedUserAgents = append([]string(nil), agents...) }
}

// WithBotExtraUserAgents appends additional User-Agent substrings to the blocked list.
func WithBotExtraUserAgents(agents ...string) BotOption {
	return func(o *BotOptions) { o.BlockedUserAgents = append(o.BlockedUserAgents, agents...) }
}

// WithBotAllowUserAgents configures User-Agent substrings that are always allowed.
func WithBotAllowUserAgents(agents ...string) BotOption {
	return func(o *BotOptions) { o.AllowedUserAgents = append([]string(nil), agents...) }
}

// WithBotTrapPaths configures decoy URL path prefixes that immediately flag bots.
func WithBotTrapPaths(paths ...string) BotOption {
	return func(o *BotOptions) { o.TrapPaths = append([]string(nil), paths...) }
}

// WithBotSkipPaths excludes URL path prefixes from bot detection.
func WithBotSkipPaths(paths ...string) BotOption {
	return func(o *BotOptions) { o.SkipPaths = append([]string(nil), paths...) }
}

// WithBotFlagMissingUA controls whether an empty User-Agent triggers detection.
func WithBotFlagMissingUA(flag bool) BotOption {
	return func(o *BotOptions) { o.FlagMissingUA = flag }
}

// WithBotLogger sets the structured logger used to record bot events.
func WithBotLogger(logger *slog.Logger) BotOption {
	return func(o *BotOptions) { o.Logger = logger }
}

// WithBotKeyFunc sets the client IP/key extractor for bot events.
func WithBotKeyFunc(fn func(*http.Request) string) BotOption {
	return func(o *BotOptions) { o.KeyFunc = fn }
}

// WithBotOnDetect registers a hook invoked whenever a bot is detected.
func WithBotOnDetect(fn func(*http.Request, BotEvent)) BotOption {
	return func(o *BotOptions) { o.OnDetect = fn }
}

// WithBotCustomDetector installs a custom bot scoring callback.
func WithBotCustomDetector(fn func(*http.Request) (int, string)) BotOption {
	return func(o *BotOptions) { o.CustomDetector = fn }
}

// BotDetector returns HTTP middleware that detects automated clients using
// User-Agent signatures, trap paths, missing headers, and optional custom rules.
//
// Callers decide how detections are handled via WithBotAction:
//   - BotActionLog (default): logs the event, calls OnDetect, stores the event
//     on the request context (readable via BotEventFrom), and allows the request.
//   - BotActionBlock: logs the event, calls OnDetect, and rejects the request
//     with BlockStatus (default 403 Forbidden).
func BotDetector(opts ...BotOption) Middleware {
	cfg := BotOptions{
		Action:            BotActionLog,
		BlockStatus:       http.StatusForbidden,
		Threshold:         100,
		BlockedUserAgents: append([]string(nil), DefaultBotUserAgents...),
		FlagMissingUA:     true,
		KeyFunc:           defaultKeyFunc,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.Action == "" {
		cfg.Action = BotActionLog
	}
	if cfg.BlockStatus <= 0 {
		cfg.BlockStatus = http.StatusForbidden
	}
	if cfg.Threshold <= 0 {
		cfg.Threshold = 100
	}
	if cfg.KeyFunc == nil {
		cfg.KeyFunc = defaultKeyFunc
	}

	blocked := lowerSlice(cfg.BlockedUserAgents)
	allowed := lowerSlice(cfg.AllowedUserAgents)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if matchesPrefix(r.URL.Path, cfg.SkipPaths) {
				next.ServeHTTP(w, r)
				return
			}

			ua := r.UserAgent()
			lowerUA := strings.ToLower(ua)
			if containsAny(lowerUA, allowed) {
				next.ServeHTTP(w, r)
				return
			}

			score := 0
			var reasons []string

			if matchesPrefix(r.URL.Path, cfg.TrapPaths) {
				score += 100
				reasons = append(reasons, "trap-path:"+r.URL.Path)
			}

			if strings.TrimSpace(ua) == "" {
				if cfg.FlagMissingUA {
					score += 100
					reasons = append(reasons, "missing-user-agent")
				}
			} else if matched := firstMatch(lowerUA, blocked); matched != "" {
				score += 100
				reasons = append(reasons, "user-agent:"+matched)
			}

			if cfg.CustomDetector != nil {
				if s, reason := cfg.CustomDetector(r); s > 0 {
					score += s
					if reason != "" {
						reasons = append(reasons, reason)
					} else {
						reasons = append(reasons, "custom")
					}
				}
			}

			if score < cfg.Threshold {
				next.ServeHTTP(w, r)
				return
			}

			ev := BotEvent{
				Reason:    strings.Join(reasons, ","),
				Score:     score,
				Action:    cfg.Action,
				IP:        cfg.KeyFunc(r),
				Method:    r.Method,
				Path:      r.URL.Path,
				UserAgent: ua,
				Timestamp: time.Now().UTC(),
			}

			logBotEvent(cfg.Logger, "bot detected", ev)
			if cfg.OnDetect != nil {
				cfg.OnDetect(r, ev)
			}

			switch cfg.Action {
			case BotActionBlock:
				http.Error(w, http.StatusText(cfg.BlockStatus), cfg.BlockStatus)
				return
			case BotActionSilent:
				w.WriteHeader(http.StatusOK)
				return
			default: // BotActionLog
				ctx := context.WithValue(r.Context(), botEventCtxKey{}, ev)
				next.ServeHTTP(w, r.WithContext(ctx))
			}
		})
	}
}

func logBotEvent(logger *slog.Logger, msg string, ev BotEvent) {
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn(msg,
		"reason", ev.Reason,
		"score", ev.Score,
		"action", string(ev.Action),
		"ip", ev.IP,
		"method", ev.Method,
		"path", ev.Path,
		"user_agent", ev.UserAgent,
	)
}

func lowerSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.ToLower(strings.TrimSpace(s)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func firstMatch(s string, needles []string) string {
	if s == "" {
		return ""
	}
	for _, n := range needles {
		if strings.Contains(s, n) {
			return n
		}
	}
	return ""
}

func containsAny(s string, needles []string) bool {
	return firstMatch(s, needles) != ""
}

func matchesPrefix(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if p != "" && strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}
