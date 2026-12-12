package commerce

import (
	"bytes"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/krewire/krewire/errs"
)

const (
	// Midtrans Provider Name
	ProviderMidtrans = "midtrans"

	// DefaultMidtransTimeout is the standard HTTP request timeout for Midtrans API.
	DefaultMidtransTimeout = 30 * time.Second

	midtransSandboxSnapBase    = "https://app.sandbox.midtrans.com"
	midtransProductionSnapBase = "https://app.midtrans.com"
	midtransSnapPath           = "/snap/v1/transactions"

	midtransSandboxAPIBase    = "https://api.sandbox.midtrans.com"
	midtransProductionAPIBase = "https://api.midtrans.com"
	midtransAPIPath           = "/v2"
)

// MidtransConfig contains credentials and options for the Midtrans provider.
type MidtransConfig struct {
	ServerKey    string
	ClientKey    string
	IsProduction bool
	HTTPClient   *http.Client
	// APIBase overrides the Core API origin (default https://api.midtrans.com
	// or its sandbox), e.g. from MIDTRANS_API_BASE to target a fake server or
	// proxy. When SnapBase is empty it also overrides the Snap origin.
	APIBase string
	// SnapBase overrides the Snap API origin (default https://app.midtrans.com
	// or its sandbox).
	SnapBase string
}

// MidtransProvider implements Provider using Midtrans Snap & Core API.
type MidtransProvider struct {
	serverKey    string
	clientKey    string
	isProduction bool
	snapURL      string
	apiURL       string
	client       *http.Client
}

// NewMidtransProvider creates a new Midtrans payment provider. An empty
// ServerKey is accepted for compatibility, but such a provider rejects every
// webhook with ErrProviderNotConfigured; programs should check their
// credentials at start-up.
func NewMidtransProvider(config MidtransConfig) (*MidtransProvider, error) {
	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{Timeout: DefaultMidtransTimeout}
	}

	snapBase, apiBase := midtransSandboxSnapBase, midtransSandboxAPIBase
	if config.IsProduction {
		snapBase, apiBase = midtransProductionSnapBase, midtransProductionAPIBase
	}
	if config.APIBase != "" {
		apiBase, snapBase = config.APIBase, config.APIBase
	}
	if config.SnapBase != "" {
		snapBase = config.SnapBase
	}
	for _, base := range []string{apiBase, snapBase} {
		if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, errs.UsageError(fmt.Sprintf("midtrans: invalid API base URL %q", base))
		}
	}
	snapURL := strings.TrimRight(snapBase, "/") + midtransSnapPath
	apiURL := strings.TrimRight(apiBase, "/") + midtransAPIPath

	return &MidtransProvider{
		serverKey:    config.ServerKey,
		clientKey:    config.ClientKey,
		isProduction: config.IsProduction,
		snapURL:      snapURL,
		apiURL:       apiURL,
		client:       config.HTTPClient,
	}, nil
}

// Name returns "midtrans".
func (m *MidtransProvider) Name() string {
	return ProviderMidtrans
}

// ClientKey returns the public client key (safe for browser frontends).
func (m *MidtransProvider) ClientKey() string {
	return m.clientKey
}

// IsProduction reports whether the provider targets the Midtrans production environment.
func (m *MidtransProvider) IsProduction() bool {
	return m.isProduction
}

type midtransSnapRequest struct {
	TransactionDetails midtransTxDetails  `json:"transaction_details"`
	CustomerDetails    *CustomerDetail    `json:"customer_details,omitempty"`
	ItemDetails        []midtransItem     `json:"item_details,omitempty"`
	CustomField1       string             `json:"custom_field1,omitempty"` // e.g. Tier
	Callbacks          *midtransCallbacks `json:"callbacks,omitempty"`
}

// midtransTxDetails sends gross_amount as a JSON number in major units,
// rendered from the integer Amount so no float rounding reaches the wire.
type midtransTxDetails struct {
	OrderID     string      `json:"order_id"`
	GrossAmount json.Number `json:"gross_amount"`
}

// midtransItem mirrors the fields ItemDetail has always sent to Midtrans.
type midtransItem struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Price    json.Number `json:"price"`
	Quantity int         `json:"quantity"`
	Category string      `json:"category,omitempty"`
}

type midtransCallbacks struct {
	Finish string `json:"finish,omitempty"`
}

type midtransSnapResponse struct {
	Token         string   `json:"token"`
	RedirectURL   string   `json:"redirect_url"`
	ErrorMessages []string `json:"error_messages,omitempty"`
}

// CreatePayment initiates a transaction using Midtrans Snap API.
func (m *MidtransProvider) CreatePayment(ctx context.Context, req PaymentRequest) (*PaymentResponse, error) {
	if strings.TrimSpace(req.OrderID) == "" {
		return nil, errs.UsageError("order_id is required")
	}
	// RoundExact: a value finer than the currency's minor unit is rejected
	// locally instead of being rounded silently.
	amount, err := req.ResolveAmount(RoundExact)
	if err != nil {
		return nil, err
	}
	if amount.Minor <= 0 {
		return nil, errs.UsageError("gross_amount must be greater than zero")
	}

	snapReq := midtransSnapRequest{
		TransactionDetails: midtransTxDetails{
			OrderID:     req.OrderID,
			GrossAmount: json.Number(amount.Decimal()),
		},
		CustomField1: string(req.Tier),
	}
	for _, it := range req.Items {
		price, err := it.ResolveUnitPrice(amount.Currency, RoundExact)
		if err != nil {
			return nil, err
		}
		if price.Currency != amount.Currency {
			return nil, errs.UsageError(fmt.Sprintf("item %s: currency %s differs from order currency %s",
				it.ID, price.Currency, amount.Currency))
		}
		snapReq.ItemDetails = append(snapReq.ItemDetails, midtransItem{ID: it.ID, Name: it.Name,
			Price: json.Number(price.Decimal()), Quantity: it.Quantity, Category: it.Category})
	}

	if req.Customer.Email != "" || req.Customer.FirstName != "" {
		snapReq.CustomerDetails = &req.Customer
	}
	if req.CallbackURL != "" {
		snapReq.Callbacks = &midtransCallbacks{Finish: req.CallbackURL}
	}

	bodyBytes, err := json.Marshal(snapReq)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("failed to serialize snap request: %v", err))
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.snapURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("failed to create http request: %v", err))
	}

	m.applyAuthHeader(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	res, err := m.client.Do(httpReq)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("midtrans snap request failed: %v", err))
	}
	defer res.Body.Close()

	respBytes, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("failed to read snap response body: %v", err))
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, errs.FailureError(
			fmt.Sprintf("midtrans snap error (status %d): %s", res.StatusCode, string(respBytes)),
		)
	}

	var snapRes midtransSnapResponse
	if err := json.Unmarshal(respBytes, &snapRes); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("failed to decode snap response: %v", err))
	}

	return &PaymentResponse{
		OrderID:    req.OrderID,
		PaymentURL: snapRes.RedirectURL,
		Token:      snapRes.Token,
		Status:     StatusPending,
		Amount:     amount,
	}, nil
}

type midtransStatusResponse struct {
	StatusCode        string `json:"status_code"`
	StatusMessage     string `json:"status_message"`
	TransactionID     string `json:"transaction_id"`
	OrderID           string `json:"order_id"`
	GrossAmount       string `json:"gross_amount"`
	Currency          string `json:"currency"`
	PaymentType       string `json:"payment_type"`
	TransactionTime   string `json:"transaction_time"`
	TransactionStatus string `json:"transaction_status"`
	FraudStatus       string `json:"fraud_status"`
	SignatureKey      string `json:"signature_key"`
}

// GetStatus checks transaction status from Midtrans Core API.
func (m *MidtransProvider) GetStatus(ctx context.Context, orderID string) (*PaymentResponse, error) {
	if strings.TrimSpace(orderID) == "" {
		return nil, errs.UsageError("order_id is required")
	}

	url := fmt.Sprintf("%s/%s/status", m.apiURL, orderID)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("failed to create http request: %v", err))
	}

	m.applyAuthHeader(httpReq)
	httpReq.Header.Set("Accept", "application/json")

	res, err := m.client.Do(httpReq)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("midtrans status request failed: %v", err))
	}
	defer res.Body.Close()

	respBytes, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("failed to read status response body: %v", err))
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, errs.FailureError(
			fmt.Sprintf("midtrans status query failed (status %d): %s", res.StatusCode, string(respBytes)),
		)
	}

	var statusRes midtransStatusResponse
	if err := json.Unmarshal(respBytes, &statusRes); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("failed to decode midtrans status response: %v", err))
	}

	amount, err := statusRes.amount()
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("midtrans status: invalid gross_amount: %v", err))
	}

	return &PaymentResponse{
		OrderID:       statusRes.OrderID,
		TransactionID: statusRes.TransactionID,
		Status:        mapMidtransStatus(statusRes.TransactionStatus, statusRes.FraudStatus),
		Amount:        amount,
	}, nil
}

// amount parses gross_amount (a decimal string such as "150000.00") exactly.
// The currency defaults to IDR when the payload does not state one.
func (r midtransStatusResponse) amount() (Amount, error) {
	if r.GrossAmount == "" {
		return Amount{}, nil
	}
	return ParseAmount(r.GrossAmount, currencyOrDefault(r.Currency), RoundExact)
}

// CancelPayment cancels a pending payment in Midtrans.
func (m *MidtransProvider) CancelPayment(ctx context.Context, orderID string) error {
	if strings.TrimSpace(orderID) == "" {
		return errs.UsageError("order_id is required")
	}

	url := fmt.Sprintf("%s/%s/cancel", m.apiURL, orderID)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("failed to create cancel request: %v", err))
	}

	m.applyAuthHeader(httpReq)
	httpReq.Header.Set("Accept", "application/json")

	res, err := m.client.Do(httpReq)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("midtrans cancel request failed: %v", err))
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		respBytes, _ := io.ReadAll(res.Body)
		return errs.FailureError(
			fmt.Sprintf("midtrans cancel failed (status %d): %s", res.StatusCode, string(respBytes)),
		)
	}

	return nil
}

// VerifyWebhook validates incoming webhook payload signatures and deserializes the event.
// Midtrans signature formula: SHA512(order_id + status_code + gross_amount + ServerKey).
// Without a server key it fails closed with ErrProviderNotConfigured: anyone
// can compute the signature for an empty key.
func (m *MidtransProvider) VerifyWebhook(payload []byte) (*WebhookEvent, error) {
	if strings.TrimSpace(m.serverKey) == "" {
		return nil, fmt.Errorf("midtrans: %w: ServerKey is empty, webhook signatures cannot be verified", ErrProviderNotConfigured)
	}
	var notif midtransStatusResponse
	if err := json.Unmarshal(payload, &notif); err != nil {
		return nil, errs.UsageError(fmt.Sprintf("failed to parse webhook json payload: %v", err))
	}

	expectedSig := CalculateMidtransSignature(notif.OrderID, notif.StatusCode, notif.GrossAmount, m.serverKey)
	if subtle.ConstantTimeCompare([]byte(notif.SignatureKey), []byte(expectedSig)) != 1 {
		return nil, errs.FailureError("invalid webhook signature: signature mismatch")
	}

	var amount float64
	if notif.GrossAmount != "" {
		amount, _ = strconv.ParseFloat(notif.GrossAmount, 64)
	}
	// An unparsable amount leaves Amount unset, as GrossAmount always has been
	// lenient; Settle then relies on the status query's amount.
	exact, _ := notif.amount()

	return &WebhookEvent{
		OrderID:           notif.OrderID,
		TransactionID:     notif.TransactionID,
		StatusCode:        notif.StatusCode,
		GrossAmount:       amount,
		Amount:            exact,
		PaymentType:       notif.PaymentType,
		TransactionStatus: mapMidtransStatus(notif.TransactionStatus, notif.FraudStatus),
		FraudStatus:       notif.FraudStatus,
		SignatureKey:      notif.SignatureKey,
		SignatureVerified: true,
		RawPayload:        payload,
	}, nil
}

// CalculateMidtransSignature computes the canonical SHA-512 signature for Midtrans webhooks.
func CalculateMidtransSignature(orderID, statusCode, grossAmount, serverKey string) string {
	raw := fmt.Sprintf("%s%s%s%s", orderID, statusCode, grossAmount, serverKey)
	hash := sha512.Sum512([]byte(raw))
	return hex.EncodeToString(hash[:])
}

func mapMidtransStatus(txStatus, fraudStatus string) PaymentStatus {
	switch strings.ToLower(txStatus) {
	case "capture":
		if strings.ToLower(fraudStatus) == "challenge" {
			return StatusPending
		}
		return StatusSettled
	case "settlement":
		return StatusSettled
	case "pending":
		return StatusPending
	case "deny":
		return StatusFailed
	case "expire":
		return StatusExpired
	case "cancel":
		return StatusCancelled
	default:
		return StatusPending
	}
}

func (m *MidtransProvider) applyAuthHeader(req *http.Request) {
	if m.serverKey != "" {
		auth := base64.StdEncoding.EncodeToString([]byte(m.serverKey + ":"))
		req.Header.Set("Authorization", "Basic "+auth)
	}
}
