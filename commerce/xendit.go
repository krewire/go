package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/errs"
)

// Xendit documentation (docs.xendit.co, read 2026-12-12):
//
//   - Authentication: "Enter your Secret API key as the username and leave the
//     password field empty" — https://docs.xendit.co/api-reference/
//   - Test and live keys — https://docs.xendit.co/docs/api-keys and
//     https://help.xendit.co/hc/en-us/articles/16516398053273-What-is-API-Key-and-How-Do-I-Create-Them
//     ("xnd_production" for live, "xnd_development" for test secret keys)
//   - Payment Sessions (hosted checkout, successor of the legacy Invoice):
//     https://docs.xendit.co/docs/migrate-to-payment-session
//   - Create a session: https://docs.xendit.co/apidocs/create-session
//   - Get a session: https://docs.xendit.co/apidocs/get-session
//   - Cancel a session: https://docs.xendit.co/apidocs/cancel-session
//   - Session webhook: https://docs.xendit.co/apidocs/webhook-notification-sent-defined-webhook-url-updates-payment-session
//   - Webhook token (x-callback-token): https://docs.xendit.co/docs/handling-webhooks
//   - Create a refund: https://docs.xendit.co/apidocs/create-a-refund
const (
	ProviderXendit = "xendit"

	// DefaultXenditTimeout is the HTTP timeout used when no client is given.
	DefaultXenditTimeout = 30 * time.Second
	// DefaultXenditRefundAPIVersion is the api-version header the refund API
	// requires (its only documented value).
	DefaultXenditRefundAPIVersion = "2024-11-11"

	// xenditAPIBase is the "servers" URL of every Payment Session and refund
	// API page. Test and live mode share it; the key selects the mode.
	xenditAPIBase = "https://api.xendit.co"

	xenditSessionsPath = "/sessions"   // POST create, GET /{id}, POST /{id}/cancel
	xenditRefundsPath  = "/v3/refunds" // POST create a refund

	// xenditSessionPrefix: payment_session_id is "prefixed `ps-`", 27 characters.
	xenditSessionPrefix = "ps-"
	xenditSessionIDLen  = 27
	// xenditReferenceMax: reference_id maxLength 64 (create-session).
	xenditReferenceMax = 64
)

// XenditEnvironment selects Xendit test or live mode. Both use the same API
// host; the secret key decides the mode, so NewXenditProvider checks that the
// key belongs to the configured environment.
type XenditEnvironment string

const (
	XenditTest XenditEnvironment = "test"
	XenditLive XenditEnvironment = "live"
)

// xenditKeyPrefixes are the documented secret-key prefixes per environment
// (help.xendit.co API key article linked above).
var xenditKeyPrefixes = map[XenditEnvironment]string{
	XenditTest: "xnd_development",
	XenditLive: "xnd_production",
}

// xenditCountries and xenditCurrencies are the country and currency enums of
// create-session.
var (
	xenditCountries  = []string{"ID", "PH", "VN", "TH", "SG", "MY"}
	xenditCurrencies = []string{"IDR", "PHP", "VND", "THB", "SGD", "MYR", "USD"}
)

// XenditConfig configures NewXenditProvider.
type XenditConfig struct {
	// SecretKey is a secret API key (Settings → API Keys). Required. It must
	// start with the prefix of Environment unless SkipKeyPrefixCheck is set.
	SecretKey string
	// CallbackToken is the webhook verification token (Settings → Webhooks).
	// Required: notifications are rejected without it.
	CallbackToken string
	// Environment is required: XenditTest or XenditLive.
	Environment XenditEnvironment
	// Sessions links reference_id to payment_session_id. Required; use a
	// durable store in production (MemoryXenditSessionStore loses it on restart).
	Sessions XenditSessionStore
	// SkipKeyPrefixCheck disables the key-prefix check, for keys whose prefix
	// Xendit changes (verify against provider docs).
	SkipKeyPrefixCheck bool
	// APIBase overrides https://api.xendit.co, for example from
	// XENDIT_API_BASE to target commercetest.XenditServer. In live mode it
	// must be https unless it points at a loopback address.
	APIBase    string
	HTTPClient *http.Client
	// Country is the session country; default "ID".
	Country string
	// AllowedChannels is sent as allowed_payment_channels (for example
	// "QRIS", "DANA"); empty lets Xendit show every activated channel.
	// XenditChannelsKey in PaymentRequest.Metadata may narrow it per payment.
	AllowedChannels []string
	// MethodChannels lists the channel codes offered for each generic
	// PaymentRequest.Method. A requested method without an entry fails with
	// ErrChannelNotEnabled (verify the codes against provider docs).
	MethodChannels map[PaymentMethod][]string
	// SessionTTL sets expires_at; zero keeps Xendit's default of 30 minutes.
	SessionTTL time.Duration
	// ItemType and ItemCategory fill the required items[].type and
	// items[].category when an ItemDetail has none; defaults
	// "PHYSICAL_PRODUCT" and "GENERAL" (verify against provider docs which
	// categories your account expects).
	ItemType     string
	ItemCategory string
	// RefundAPIVersion is the api-version header of the refund API; default
	// DefaultXenditRefundAPIVersion.
	RefundAPIVersion string
	// ReadOnly refuses CreatePayment with ErrProviderReadOnly while GetStatus,
	// VerifyWebhook, CancelPayment and Refund keep working (migrations).
	ReadOnly bool
	// Now is for tests; default time.Now.
	Now func() time.Time
}

// ErrXenditAuth is matched (errors.Is) by Xendit authentication failures.
var ErrXenditAuth = errors.New("commerce: xendit authentication failed")

// XenditError is a non-success Xendit response: HTTP status plus Xendit's
// error_code and message. It never carries the raw body, headers or keys.
type XenditError struct {
	Op         string `json:"op"`
	HTTPStatus int    `json:"http_status"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message,omitempty"`
}

func (e *XenditError) Error() string {
	s := fmt.Sprintf("xendit %s: HTTP %d", e.Op, e.HTTPStatus)
	if e.Code != "" {
		s += " " + e.Code
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// Unwrap reports ErrXenditAuth for 401 / INVALID_API_KEY and
// ErrRefundUnsupported for REFUND_NOT_SUPPORTED.
func (e *XenditError) Unwrap() error {
	switch {
	case e.HTTPStatus == http.StatusUnauthorized || e.Code == "INVALID_API_KEY":
		return ErrXenditAuth
	case e.Code == "REFUND_NOT_SUPPORTED":
		return ErrRefundUnsupported
	}
	return nil
}

// XenditProvider implements Provider and Refunder for Xendit Payment
// Sessions (session_type PAY, mode PAYMENT_LINK: Xendit-hosted checkout).
type XenditProvider struct {
	cfg      XenditConfig
	base     string
	client   *http.Client
	statusMu sync.Mutex
	lastOK   time.Time
	lastErr  string
}

// NewXenditProvider validates cfg and returns a provider. Errors name the
// offending setting and never include credential values.
func NewXenditProvider(cfg XenditConfig) (*XenditProvider, error) {
	var problems []string
	key := strings.TrimSpace(cfg.SecretKey)
	if key == "" {
		problems = append(problems, "SecretKey is empty")
	}
	if strings.TrimSpace(cfg.CallbackToken) == "" {
		problems = append(problems, "CallbackToken is empty; notifications could not be verified")
	}
	if cfg.Sessions == nil {
		problems = append(problems, "Sessions is nil; a session store is required to query orders by reference_id")
	}
	prefix, ok := xenditKeyPrefixes[cfg.Environment]
	if !ok {
		problems = append(problems, fmt.Sprintf("Environment must be %q or %q", XenditTest, XenditLive))
	} else if key != "" && !cfg.SkipKeyPrefixCheck && !strings.HasPrefix(key, prefix) {
		problems = append(problems, fmt.Sprintf("SecretKey does not start with %q, the %s-mode prefix", prefix, cfg.Environment))
	}
	base := cfg.APIBase
	if base == "" {
		base = xenditAPIBase
	}
	if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		problems = append(problems, fmt.Sprintf("APIBase %q is not an http(s) URL", base))
	} else if cfg.Environment == XenditLive && u.Scheme != "https" && !isLoopback(u.Hostname()) {
		problems = append(problems, "Environment is live but APIBase is not https")
	}
	if cfg.Country == "" {
		cfg.Country = "ID"
	}
	if !containsString(xenditCountries, cfg.Country) {
		problems = append(problems, fmt.Sprintf("Country %q is not one of %s", cfg.Country, strings.Join(xenditCountries, ", ")))
	}
	if cfg.SessionTTL < 0 {
		problems = append(problems, "SessionTTL is negative")
	}
	if len(problems) > 0 {
		return nil, errs.UsageError("xendit config: " + strings.Join(problems, "; "))
	}
	p := &XenditProvider{cfg: cfg, base: strings.TrimRight(base, "/"), client: cfg.HTTPClient}
	if p.client == nil {
		p.client = &http.Client{Timeout: DefaultXenditTimeout}
	}
	if p.cfg.ItemType == "" {
		p.cfg.ItemType = "PHYSICAL_PRODUCT"
	}
	if p.cfg.ItemCategory == "" {
		p.cfg.ItemCategory = "GENERAL"
	}
	if p.cfg.RefundAPIVersion == "" {
		p.cfg.RefundAPIVersion = DefaultXenditRefundAPIVersion
	}
	if p.cfg.Now == nil {
		p.cfg.Now = time.Now
	}
	return p, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Name returns "xendit".
func (p *XenditProvider) Name() string { return ProviderXendit }

// Environment returns the configured environment.
func (p *XenditProvider) Environment() XenditEnvironment { return p.cfg.Environment }

// XenditReadiness is a secret-free snapshot for diagnosing payment problems.
type XenditReadiness struct {
	Provider        string            `json:"provider"`
	Environment     XenditEnvironment `json:"environment"`
	APIBase         string            `json:"api_base"`
	Country         string            `json:"country"`
	AllowedChannels []string          `json:"allowed_channels,omitempty"`
	ReadOnly        bool              `json:"read_only"`
	// Credentials reports which credentials are present, never their values.
	Credentials     map[string]bool `json:"credentials"`
	LastStatusOK    time.Time       `json:"last_status_ok,omitzero"`
	LastStatusError string          `json:"last_status_error,omitempty"`
}

// Readiness reports configuration and the last status call without making
// a network call or exposing credentials.
func (p *XenditProvider) Readiness() XenditReadiness {
	r := XenditReadiness{Provider: ProviderXendit, Environment: p.cfg.Environment, APIBase: p.base,
		Country: p.cfg.Country, AllowedChannels: append([]string(nil), p.cfg.AllowedChannels...),
		ReadOnly:    p.cfg.ReadOnly,
		Credentials: map[string]bool{"secret_key": p.cfg.SecretKey != "", "callback_token": p.cfg.CallbackToken != ""}}
	p.statusMu.Lock()
	r.LastStatusOK, r.LastStatusError = p.lastOK, p.lastErr
	p.statusMu.Unlock()
	return r
}

func (p *XenditProvider) recordStatus(err error) {
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	if err != nil {
		p.lastErr = err.Error()
		return
	}
	p.lastOK, p.lastErr = p.cfg.Now(), ""
}

// call sends an authenticated JSON request and decodes a 2xx body into out.
func (p *XenditProvider) call(ctx context.Context, op, method, path string, body any, header map[string]string, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return errs.FailureError(fmt.Sprintf("xendit %s: encode request failed", op))
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, rd)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("xendit %s: build request failed", op))
	}
	req.SetBasicAuth(p.cfg.SecretKey, "") // secret key as username, empty password
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := p.client.Do(req)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("xendit %s: request failed: %v", op, redactURLError(err)))
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return errs.FailureError(fmt.Sprintf("xendit %s: read response failed", op))
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var e struct {
			ErrorCode string `json:"error_code"`
			Message   string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		msg := e.Message
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return &XenditError{Op: op, HTTPStatus: res.StatusCode, Code: e.ErrorCode, Message: msg}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return errs.FailureError(fmt.Sprintf("xendit %s: decode response failed", op))
	}
	return nil
}
