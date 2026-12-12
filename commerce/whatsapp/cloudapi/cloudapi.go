// Package cloudapi is the reference whatsapp.Channel and whatsapp.Webhook
// for the official WhatsApp Business Platform Cloud API, built on the
// standard library only (net/http, crypto/hmac).
//
// Verified against Meta's documentation (developers.facebook.com, fetched
// 2026-12-12):
//
//   - Send: POST https://graph.facebook.com/<VERSION>/<PHONE_NUMBER_ID>/messages
//     with "Authorization: Bearer <token>" and messaging_product "whatsapp",
//     recipient_type "individual", to, type and a body object named after
//     the type (text.body, text.preview_url). The response carries
//     messages[].id (the wamid that status webhooks refer to) and does not
//     mean delivery.
//   - Templates must be APPROVED before sending; they are the only messages
//     allowed outside the 24-hour customer service window. Names are at most
//     512 lowercase alphanumeric characters and underscores. Named
//     parameters carry parameter_name.
//   - Webhooks: the GET handshake carries hub.mode=subscribe,
//     hub.verify_token and hub.challenge; answer 200 with the challenge.
//     POST payloads are signed in X-Hub-Signature-256 as "sha256=" plus the
//     HMAC-SHA256 of the payload keyed with the app secret; answer 200.
//     Meta retries non-200 deliveries for up to 7 days, so duplicates occur.
//     Payloads are up to 3 MB.
//   - Status webhooks report sent, delivered, read, failed and played, with
//     errors[].code, title and error_data.details on failure.
//   - Error codes 1, 2, 4, 80007, 130429, 131000 and 131056 are worth a
//     later retry; others (for example 131050, 131047, 132001, 190) are not.
//   - GET /<VERSION>/<PHONE_NUMBER_ID>?fields=status,... reads the number;
//     it must be CONNECTED to send.
//
// Configurable and to verify against provider docs before production:
// APIVersion (default v27.0, the version in Meta's current examples),
// APIBase, StatusFields, RetryableCodes, and the template "components"
// layout (type "body"/"header" with parameters of type "text"), which the
// fetched reference pages did not render in full.
package cloudapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/whatsapp"
)

// Provider is the Channel and Event provider name.
const Provider = "whatsapp_cloud"

// Defaults. Verify against provider docs: Meta versions the Graph API and
// retires old versions on a schedule.
const (
	DefaultAPIBase      = "https://graph.facebook.com"
	DefaultAPIVersion   = "v27.0"
	DefaultStatusFields = "status,quality_rating,throughput,display_phone_number"
)

// DefaultRetryableCodes are the Cloud API error codes Meta's error-code
// reference advises retrying later: 1 and 2 (service), 4 and 80007 (API
// rate limits), 130429 (throughput), 131000 (unknown), 131056 (pair rate).
var DefaultRetryableCodes = []int{1, 2, 4, 80007, 130429, 131000, 131056}

// codeStoppedMarketing: "This recipient has chosen to stop receiving
// marketing messages on WhatsApp from your business."
const codeStoppedMarketing = 131050

// Config configures a Client.
type Config struct {
	PhoneNumberID string // business phone number ID (the sender)
	AccessToken   string // system-user or business token
	AppSecret     string // app secret: keys X-Hub-Signature-256
	VerifyToken   string // the Verify Token set in the App Dashboard
	APIBase       string // default DefaultAPIBase
	APIVersion    string // default DefaultAPIVersion
	StatusFields  string // default DefaultStatusFields
	// RetryableCodes overrides DefaultRetryableCodes.
	RetryableCodes []int
	HTTPClient     *http.Client // default: 15 s timeout
}

// Client implements whatsapp.Channel and whatsapp.Webhook.
type Client struct{ cfg Config }

// New validates cfg and applies defaults. AccessToken and PhoneNumberID are
// needed to send; AppSecret and VerifyToken to receive webhooks.
func New(cfg Config) (*Client, error) {
	if cfg.PhoneNumberID == "" {
		return nil, errors.New("cloudapi: PhoneNumberID is required")
	}
	if cfg.APIBase == "" {
		cfg.APIBase = DefaultAPIBase
	}
	if cfg.APIVersion == "" {
		cfg.APIVersion = DefaultAPIVersion
	}
	if cfg.StatusFields == "" {
		cfg.StatusFields = DefaultStatusFields
	}
	if cfg.RetryableCodes == nil {
		cfg.RetryableCodes = DefaultRetryableCodes
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	u, err := url.Parse(cfg.APIBase)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("cloudapi: invalid APIBase %q", cfg.APIBase)
	}
	cfg.APIBase = strings.TrimRight(cfg.APIBase, "/")
	return &Client{cfg: cfg}, nil
}

// Name implements whatsapp.Channel.
func (c *Client) Name() string { return Provider }

// Sender implements whatsapp.Channel.
func (c *Client) Sender() string { return c.cfg.PhoneNumberID }

func (c *Client) endpoint(suffix string) string {
	return c.cfg.APIBase + "/" + c.cfg.APIVersion + "/" + url.PathEscape(c.cfg.PhoneNumberID) + suffix
}

type textBody struct {
	PreviewURL bool   `json:"preview_url,omitempty"`
	Body       string `json:"body"`
}

type param struct {
	Type          string `json:"type"`
	Text          string `json:"text"`
	ParameterName string `json:"parameter_name,omitempty"`
}

type component struct {
	Type       string  `json:"type"`
	Parameters []param `json:"parameters"`
}

type templateBody struct {
	Name       string            `json:"name"`
	Language   map[string]string `json:"language"`
	Components []component       `json:"components,omitempty"`
}

type sendRequest struct {
	MessagingProduct string        `json:"messaging_product"`
	RecipientType    string        `json:"recipient_type"`
	To               string        `json:"to"`
	Type             string        `json:"type"`
	Text             *textBody     `json:"text,omitempty"`
	Template         *templateBody `json:"template,omitempty"`
}

type sendResponse struct {
	Contacts []struct {
		Input string `json:"input"`
		WaID  string `json:"wa_id"`
	} `json:"contacts"`
	Messages []struct {
		ID string `json:"id"`
	} `json:"messages"`
}

// Send implements whatsapp.Channel with a text message.
func (c *Client) Send(ctx context.Context, m whatsapp.Message) (whatsapp.SendResult, error) {
	to, err := commerce.NormalizePhone(m.To)
	if err != nil {
		return whatsapp.SendResult{}, err
	}
	if strings.TrimSpace(m.Text) == "" {
		return whatsapp.SendResult{}, &commerce.ValidationError{Fields: []commerce.FieldError{{Field: "text", Code: "required", Message: "must not be empty"}}}
	}
	return c.send(ctx, sendRequest{MessagingProduct: "whatsapp", RecipientType: "individual", To: to, Type: "text",
		Text: &textBody{PreviewURL: m.PreviewURL, Body: m.Text}})
}

var (
	templateName = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)
	paramName    = regexp.MustCompile(`^[a-z_]+$`)
)

// ValidateTemplate checks the template rules Meta documents: a name of at
// most 512 lowercase alphanumeric characters and underscores, a language,
// and named parameters of lowercase letters and underscores. It cannot
// check approval; the API rejects unapproved templates with code 132001.
func ValidateTemplate(m whatsapp.TemplateMessage) error {
	var f []commerce.FieldError
	if !templateName.MatchString(m.Name) {
		f = append(f, commerce.FieldError{Field: "name", Code: "invalid", Message: "lowercase letters, digits and underscores, at most 512"})
	}
	if m.Language == "" {
		f = append(f, commerce.FieldError{Field: "language", Code: "required", Message: "the approved template language, such as en_US or id"})
	}
	for _, p := range slices.Concat(m.Header, m.Body) {
		if p.Name != "" && !paramName.MatchString(p.Name) {
			f = append(f, commerce.FieldError{Field: "parameters", Code: "invalid", Message: fmt.Sprintf("named parameter %q must be lowercase letters and underscores", p.Name)})
		}
	}
	if len(f) > 0 {
		return &commerce.ValidationError{Fields: f}
	}
	return nil
}

// SendTemplate implements whatsapp.Channel.
func (c *Client) SendTemplate(ctx context.Context, m whatsapp.TemplateMessage) (whatsapp.SendResult, error) {
	to, err := commerce.NormalizePhone(m.To)
	if err != nil {
		return whatsapp.SendResult{}, err
	}
	if err := ValidateTemplate(m); err != nil {
		return whatsapp.SendResult{}, err
	}
	tb := &templateBody{Name: m.Name, Language: map[string]string{"code": m.Language}}
	for _, part := range []struct {
		typ    string
		params []whatsapp.TemplateParam
	}{{"header", m.Header}, {"body", m.Body}} {
		if len(part.params) == 0 {
			continue
		}
		comp := component{Type: part.typ}
		for _, p := range part.params {
			comp.Parameters = append(comp.Parameters, param{Type: "text", Text: p.Text, ParameterName: p.Name})
		}
		tb.Components = append(tb.Components, comp)
	}
	return c.send(ctx, sendRequest{MessagingProduct: "whatsapp", RecipientType: "individual", To: to, Type: "template", Template: tb})
}

func (c *Client) send(ctx context.Context, req sendRequest) (whatsapp.SendResult, error) {
	var out sendResponse
	if err := c.do(ctx, http.MethodPost, c.endpoint("/messages"), req, &out); err != nil {
		return whatsapp.SendResult{}, err
	}
	if len(out.Messages) == 0 || out.Messages[0].ID == "" {
		return whatsapp.SendResult{}, &whatsapp.SendError{Provider: Provider, Reason: "response without message id", Retryable: true}
	}
	res := whatsapp.SendResult{ProviderID: out.Messages[0].ID}
	if len(out.Contacts) > 0 {
		res.Recipient = out.Contacts[0].WaID
	}
	return res, nil
}

// Status implements whatsapp.Channel by reading the phone number. A number
// that is not CONNECTED is degraded; an unreachable API is disconnected.
func (c *Client) Status(ctx context.Context) (whatsapp.ChannelStatus, error) {
	st := whatsapp.ChannelStatus{Provider: Provider, Sender: c.cfg.PhoneNumberID, Health: whatsapp.HealthDisconnected}
	var out map[string]any
	if err := c.do(ctx, http.MethodGet, c.endpoint("?fields="+url.QueryEscape(c.cfg.StatusFields)), nil, &out); err != nil {
		return st, err
	}
	st.Detail = map[string]string{}
	for k, v := range out {
		if s, ok := v.(string); ok {
			st.Detail[k] = s
		}
	}
	st.Health = whatsapp.HealthDegraded
	if strings.EqualFold(st.Detail["status"], "CONNECTED") {
		st.Health = whatsapp.HealthConnected
	}
	return st, nil
}

type apiError struct {
	Error struct {
		Message   string `json:"message"`
		Type      string `json:"type"`
		Code      int    `json:"code"`
		ErrorData struct {
			Details string `json:"details"`
		} `json:"error_data"`
		FBTraceID string `json:"fbtrace_id"`
	} `json:"error"`
}

func (c *Client) do(ctx context.Context, method, u string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.AccessToken)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return &whatsapp.SendError{Provider: Provider, Reason: "provider unreachable", Retryable: true,
			Err: errors.Join(whatsapp.ErrDisconnected, err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return &whatsapp.SendError{Provider: Provider, Reason: "read response", Retryable: true, Err: err}
	}
	if resp.StatusCode/100 != 2 {
		return c.classify(resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &whatsapp.SendError{Provider: Provider, Reason: "malformed response", Retryable: true, Err: err}
	}
	return nil
}

func (c *Client) classify(status int, raw []byte) error {
	var ae apiError
	_ = json.Unmarshal(raw, &ae)
	e := &whatsapp.SendError{Provider: Provider, Reason: fmt.Sprintf("HTTP %d", status)}
	if ae.Error.Code != 0 || ae.Error.Message != "" {
		e.Code = strconv.Itoa(ae.Error.Code)
		e.Reason = ae.Error.Message
		if d := ae.Error.ErrorData.Details; d != "" {
			e.Reason += ": " + d
		}
		e.Retryable = slices.Contains(c.cfg.RetryableCodes, ae.Error.Code)
		e.OptedOut = ae.Error.Code == codeStoppedMarketing
	} else {
		e.Retryable = status >= 500 || status == http.StatusTooManyRequests
	}
	return e
}

var (
	_ whatsapp.Channel = (*Client)(nil)
	_ whatsapp.Webhook = (*Client)(nil)
)
