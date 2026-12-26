# `pkg.krewire.com/go/security`

Unified entry point for Krewire security: encryption/signing (`crypto`), input validation (`validation`), licensing (`license`), and HTTP hardening/CSRF/bot detection/honeypot (`http`).

Subpackages remain available for backward compatibility.

## Bot Detector

```go
// Option 1: log and allow requests through (inspect via security.BotEventFrom)
handler = security.BotDetector(
	security.WithBotAction(security.BotActionLog),
	security.WithBotAllowUserAgents("Googlebot"),
	security.WithBotSkipPaths("/healthz"),
)(mux)

// Option 2: log and block requests with HTTP 403 (or custom status)
handler = security.BotDetector(
	security.WithBotAction(security.BotActionBlock),
	security.WithBotBlockStatus(http.StatusForbidden),
	security.WithBotTrapPaths("/.env", "/wp-admin"),
)(mux)
```

## Honeypot

```go
secret := []byte(os.Getenv("HONEYPOT_SECRET"))

handler = security.Honeypot(
	security.WithHoneypotField("website_url"),
	security.WithHoneypotTimestamp("form_rendered_at", 2*time.Second),
	security.WithHoneypotSecret(secret),
	security.WithHoneypotAction(security.BotActionBlock), // BotActionLog | BotActionBlock | BotActionSilent
)(mux)
```

Embed `security.HoneypotTimestamp(secret)` inside a hidden form field when enforcing minimum submit time.
