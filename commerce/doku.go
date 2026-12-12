package commerce

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/errs"
)

// DOKU endpoints. Sandbox and production hosts, and the Checkout paths, are
// from https://developers.doku.com/accept-payments/doku-checkout/integration-guide/backend-integration
// (create payment), https://developers.doku.com/get-started-with-doku-api/check-status-api/non-snap
// (status) and https://developers.doku.com/accept-payments/doku-checkout/order-and-notification-handling/cancel-order-api
// (cancel). SNAP uses the same hosts:
// https://developers.doku.com/get-started-with-doku-api/check-status-api/snap
const (
	ProviderDOKU = "doku"

	// DefaultDOKUTimeout is the HTTP timeout used when no client is given.
	DefaultDOKUTimeout = 30 * time.Second

	dokuSandboxBase    = "https://api-sandbox.doku.com"
	dokuProductionBase = "https://api.doku.com"
	dokuProductionHost = "api.doku.com"

	dokuCheckoutPath = "/checkout/v1/payment"
	dokuStatusPath   = "/orders/v1/status/"
	dokuCancelPath   = "/checkout/v3/cancellations"
	dokuTokenPath    = "/authorization/v1/access-token/b2b"

	// dokuMaxAmount: order.amount is IDR "without decimal. Max length: 12".
	dokuMaxAmount = 999_999_999_999
)

// DOKUEnvironment selects the DOKU environment. Sandbox and production use
// separate credentials; mixing them fails in confusing ways, so NewDOKUProvider
// rejects configurations that point one environment at the other's host.
type DOKUEnvironment string

const (
	DOKUSandbox    DOKUEnvironment = "sandbox"
	DOKUProduction DOKUEnvironment = "production"
)

// DOKUSNAPTokenSource selects the access token in the string to sign of
// SNAP notifications. DOKU's docs say the notification carries
// "Authorization: Bearer <token obtained from Get B2B Token API>" and is
// signed HMAC-SHA512 with that token; DOKU's SDKs disagree on which token is
// meant. Verify against provider docs and your sandbox traffic.
type DOKUSNAPTokenSource string

const (
	// SNAPTokenFromHeader signs with the bearer token in the notification's
	// Authorization header (default).
	SNAPTokenFromHeader DOKUSNAPTokenSource = "authorization_header"
	// SNAPTokenOwn signs with the provider's cached B2B token from DOKU.
	SNAPTokenOwn DOKUSNAPTokenSource = "own_b2b_token"
)

// DOKUConfig configures NewDOKUProvider.
type DOKUConfig struct {
	// ClientID and SecretKey are the API keys from the DOKU dashboard
	// (Integrations → API Keys). Required.
	ClientID  string
	SecretKey string
	// Environment is required: DOKUSandbox or DOKUProduction.
	Environment DOKUEnvironment
	// APIBase overrides the API origin (for example from DOKU_API_BASE to
	// target commercetest.DOKUServer). It must not be DOKU's production host
	// in sandbox, nor a sandbox host in production.
	APIBase    string
	HTTPClient *http.Client
	// EnabledChannels is the allow-list of DOKU payment_method_types values
	// activated for this merchant (for example "QRIS",
	// "VIRTUAL_ACCOUNT_BCA"). Required. Channels need DOKU's own activation;
	// listing one here does not activate it.
	EnabledChannels []string
	// PaymentDueMinutes is payment.payment_due_date; default 60.
	PaymentDueMinutes int
	// InvoiceIDs, when set, issues the DOKU invoice_number for each order
	// code. Configure it with DOKUInvoiceIDConfig.
	InvoiceIDs *InvoiceIDMapper
	// InvoiceMaxLength bounds order IDs sent as-is when InvoiceIDs is nil.
	// Default 30: DOKU allows 64, but only 30 when the card channel is active.
	InvoiceMaxLength int
	// NotificationPath overrides the Request-Target used to verify Checkout
	// notifications (default: the path of the received request). Set it when
	// a proxy rewrites the path DOKU called.
	NotificationPath string

	// SNAPPrivateKeyPEM enables the SNAP access-token flow (PKCS#1 or #8).
	SNAPPrivateKeyPEM string
	// SNAPSecretKey is the HMAC-SHA512 key of SNAP symmetric signatures;
	// defaults to SecretKey. Verify against provider docs which dashboard key
	// your account uses.
	SNAPSecretKey string
	// SNAPNotificationToken picks the access token placed in the string to
	// sign of SNAP notifications (verify against provider docs).
	SNAPNotificationToken DOKUSNAPTokenSource
	// SNAPTimestampZone formats SNAP X-TIMESTAMP; default UTC+07:00 as in
	// DOKU's samples (verify against provider docs).
	SNAPTimestampZone *time.Location
	// TokenRefreshSkew refreshes the SNAP token this long before expiry;
	// default 60s.
	TokenRefreshSkew time.Duration
	// Now and Rand are for tests; default time.Now and crypto/rand.Reader.
	Now  func() time.Time
	Rand io.Reader
}

// DOKUInvoiceIDConfig returns an InvoiceIDConfig within DOKU's invoice_number
// limits: at most maxLength characters (64, or 30 with the card channel
// active), letters and digits only since symbols are refused on some channels.
func DOKUInvoiceIDConfig(maxLength int, prefix string) InvoiceIDConfig {
	return InvoiceIDConfig{MaxLength: maxLength, Prefix: prefix, Alphabet: DefaultInvoiceAlphabet}
}

// ErrChannelNotEnabled is matched (errors.Is) by requests for a payment
// channel outside the configured allow-list. No network call is made.
var ErrChannelNotEnabled = errors.New("commerce: payment channel not enabled")

// ErrDOKUAuth is matched (errors.Is) by DOKU authentication failures.
var ErrDOKUAuth = errors.New("commerce: doku authentication failed")

// DOKUError is a non-success DOKU response. It never carries the raw body,
// headers, signatures or tokens.
type DOKUError struct {
	Op         string   `json:"op"`
	HTTPStatus int      `json:"http_status"`
	Code       string   `json:"code,omitempty"`
	Messages   []string `json:"messages,omitempty"`
}

func (e *DOKUError) Error() string {
	s := fmt.Sprintf("doku %s: HTTP %d", e.Op, e.HTTPStatus)
	if e.Code != "" {
		s += " code " + e.Code
	}
	if len(e.Messages) > 0 {
		s += ": " + strings.Join(e.Messages, "; ")
	}
	return s
}

// Unwrap reports ErrDOKUAuth for 401 responses and SNAP 401xxxx codes.
func (e *DOKUError) Unwrap() error {
	if e.HTTPStatus == http.StatusUnauthorized || strings.HasPrefix(e.Code, "401") {
		return ErrDOKUAuth
	}
	return nil
}

// DOKUProvider implements Provider for DOKU Checkout, with SNAP access
// tokens and SNAP notification verification.
type DOKUProvider struct {
	cfg      DOKUConfig
	base     string
	enabled  map[string]bool
	snapKey  *rsa.PrivateKey
	snapSec  string
	client   *http.Client
	tokens   snapTokenCache
	statusMu sync.Mutex
	lastOK   time.Time
	lastErr  string
}

// NewDOKUProvider validates cfg and returns a provider. Errors name the
// offending setting and never include credential values.
func NewDOKUProvider(cfg DOKUConfig) (*DOKUProvider, error) {
	var problems []string
	if strings.TrimSpace(cfg.ClientID) == "" {
		problems = append(problems, "ClientID is empty")
	}
	if strings.TrimSpace(cfg.SecretKey) == "" {
		problems = append(problems, "SecretKey is empty")
	}
	if len(cfg.EnabledChannels) == 0 {
		problems = append(problems, "EnabledChannels is empty; list the DOKU channels activated for this merchant")
	}
	base := cfg.APIBase
	switch cfg.Environment {
	case DOKUSandbox:
		if base == "" {
			base = dokuSandboxBase
		}
	case DOKUProduction:
		if base == "" {
			base = dokuProductionBase
		}
	default:
		problems = append(problems, fmt.Sprintf("Environment must be %q or %q", DOKUSandbox, DOKUProduction))
	}
	if u, err := url.Parse(base); base != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
		problems = append(problems, fmt.Sprintf("APIBase %q is not an http(s) URL", base))
	} else if err == nil && base != "" {
		host := strings.ToLower(u.Hostname())
		if cfg.Environment == DOKUProduction && strings.Contains(host, "sandbox") {
			problems = append(problems, "Environment is production but APIBase points at a sandbox host")
		}
		if cfg.Environment == DOKUSandbox && host == dokuProductionHost {
			problems = append(problems, "Environment is sandbox but APIBase points at the production host")
		}
	}
	p := &DOKUProvider{cfg: cfg, base: strings.TrimRight(base, "/"), enabled: map[string]bool{}, client: cfg.HTTPClient}
	for _, ch := range cfg.EnabledChannels {
		p.enabled[strings.ToUpper(strings.TrimSpace(ch))] = true
	}
	if cfg.SNAPPrivateKeyPEM != "" {
		k, err := ParseDOKUPrivateKey(cfg.SNAPPrivateKeyPEM)
		if err != nil {
			problems = append(problems, err.Error())
		}
		p.snapKey = k
	}
	if len(problems) > 0 {
		return nil, errs.UsageError("doku config: " + strings.Join(problems, "; "))
	}
	if p.client == nil {
		p.client = &http.Client{Timeout: DefaultDOKUTimeout}
	}
	if p.cfg.PaymentDueMinutes <= 0 {
		p.cfg.PaymentDueMinutes = 60
	}
	if p.cfg.InvoiceMaxLength <= 0 {
		p.cfg.InvoiceMaxLength = 30
	}
	if p.cfg.Now == nil {
		p.cfg.Now = time.Now
	}
	if p.cfg.Rand == nil {
		p.cfg.Rand = rand.Reader
	}
	if p.cfg.SNAPTimestampZone == nil {
		p.cfg.SNAPTimestampZone = time.FixedZone("UTC+7", 7*60*60)
	}
	if p.cfg.TokenRefreshSkew <= 0 {
		p.cfg.TokenRefreshSkew = time.Minute
	}
	p.snapSec = cfg.SNAPSecretKey
	if p.snapSec == "" {
		p.snapSec = cfg.SecretKey
	}
	return p, nil
}

// Name returns "doku".
func (p *DOKUProvider) Name() string { return ProviderDOKU }

// Environment returns the configured environment.
func (p *DOKUProvider) Environment() DOKUEnvironment { return p.cfg.Environment }

// requestID returns a random 32-character hex Request-Id (DOKU allows 128).
func (p *DOKUProvider) requestID() (string, error) {
	b := make([]byte, 16)
	if _, err := io.ReadFull(p.cfg.Rand, b); err != nil {
		return "", errs.FailureError("doku: request ID randomness unavailable")
	}
	return hex.EncodeToString(b), nil
}

// DOKUReadiness is a secret-free snapshot for diagnosing payment problems.
type DOKUReadiness struct {
	Provider        string          `json:"provider"`
	Environment     DOKUEnvironment `json:"environment"`
	APIBase         string          `json:"api_base"`
	EnabledChannels []string        `json:"enabled_channels"`
	// Credentials reports which credentials are present, never their values.
	Credentials        map[string]bool `json:"credentials"`
	SNAPEnabled        bool            `json:"snap_enabled"`
	SNAPTokenCached    bool            `json:"snap_token_cached"`
	SNAPTokenExpiresAt time.Time       `json:"snap_token_expires_at,omitzero"`
	LastStatusOK       time.Time       `json:"last_status_ok,omitzero"`
	LastStatusError    string          `json:"last_status_error,omitempty"`
}

// Readiness reports the environment, enabled channels, which credentials are
// configured and the last successful status call. It makes no network call.
func (p *DOKUProvider) Readiness() DOKUReadiness {
	r := DOKUReadiness{Provider: ProviderDOKU, Environment: p.cfg.Environment, APIBase: p.base,
		EnabledChannels: append([]string(nil), p.cfg.EnabledChannels...),
		Credentials: map[string]bool{
			"client_id": p.cfg.ClientID != "", "secret_key": p.cfg.SecretKey != "",
			"snap_private_key": p.snapKey != nil, "snap_secret_key": p.cfg.SNAPSecretKey != "",
		},
		SNAPEnabled: p.snapKey != nil}
	r.SNAPTokenExpiresAt, r.SNAPTokenCached = p.tokens.expiry(p.cfg.Now())
	p.statusMu.Lock()
	r.LastStatusOK, r.LastStatusError = p.lastOK, p.lastErr
	p.statusMu.Unlock()
	return r
}

// send performs req and decodes a 2xx JSON body into out. Error responses
// are reduced to status, code and DOKU's messages.
func (p *DOKUProvider) send(req *http.Request, op string, out any) error {
	res, err := p.client.Do(req)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("doku %s: request failed: %v", op, redactURLError(err)))
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return errs.FailureError(fmt.Sprintf("doku %s: read response failed", op))
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var e struct {
			ErrorMessages   []string `json:"error_messages"`
			ResponseCode    string   `json:"responseCode"`
			ResponseMessage string   `json:"responseMessage"`
		}
		_ = json.Unmarshal(b, &e)
		de := &DOKUError{Op: op, HTTPStatus: res.StatusCode, Code: e.ResponseCode, Messages: e.ErrorMessages}
		if e.ResponseMessage != "" {
			de.Messages = append(de.Messages, e.ResponseMessage)
		}
		return de
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return errs.FailureError(fmt.Sprintf("doku %s: decode response failed", op))
	}
	return nil
}

// redactURLError keeps transport errors but drops the URL's query.
func redactURLError(err error) string {
	if ue, ok := err.(*url.Error); ok {
		return ue.Op + ": " + ue.Err.Error()
	}
	return err.Error()
}
