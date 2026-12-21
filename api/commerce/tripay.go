package commerce

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	tripayProdBaseURL    = "https://tripay.co.id/api"
	tripaySandboxBaseURL = "https://tripay.co.id/api-sandbox"
)

var (
	// ErrTripayConfig indicates missing required Tripay credentials.
	ErrTripayConfig = errors.New("commerce/tripay: api_key, private_key, and merchant_code are required")
	// ErrTripaySignature indicates a webhook HMAC signature mismatch.
	ErrTripaySignature = errors.New("commerce/tripay: invalid webhook signature")
	// ErrTripayCancelUnsupported indicates Tripay does not expose API cancellation for closed payments.
	ErrTripayCancelUnsupported = errors.New("commerce/tripay: cancel not supported; transactions expire automatically")
)

// TripayConfig configures a TripayProvider instance.
type TripayConfig struct {
	APIKey         string
	PrivateKey     string
	MerchantCode   string
	DefaultChannel string
	Sandbox        bool
	BaseURL        string
	HTTPClient     *http.Client
}

// TripayProvider implements Provider for Tripay (supports individual/personal Indonesian accounts).
type TripayProvider struct {
	apiKey         string
	privateKey     string
	merchantCode   string
	defaultChannel string
	baseURL        string
	client         *http.Client
}

var _ Provider = (*TripayProvider)(nil)

// NewTripay validates cfg and returns a configured TripayProvider.
func NewTripay(cfg TripayConfig) (*TripayProvider, error) {
	apiKey := strings.TrimSpace(cfg.APIKey)
	privateKey := strings.TrimSpace(cfg.PrivateKey)
	merchantCode := strings.TrimSpace(cfg.MerchantCode)
	if apiKey == "" || privateKey == "" || merchantCode == "" {
		return nil, ErrTripayConfig
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		if cfg.Sandbox {
			baseURL = tripaySandboxBaseURL
		} else {
			baseURL = tripayProdBaseURL
		}
	}
	channel := strings.TrimSpace(cfg.DefaultChannel)
	if channel == "" {
		channel = "QRIS"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &TripayProvider{
		apiKey:         apiKey,
		privateKey:     privateKey,
		merchantCode:   merchantCode,
		defaultChannel: channel,
		baseURL:        baseURL,
		client:         client,
	}, nil
}

// NewTripayFromEnv constructs a TripayProvider from environment variables:
// TRIPAY_API_KEY, TRIPAY_PRIVATE_KEY, TRIPAY_MERCHANT_CODE, TRIPAY_SANDBOX, TRIPAY_CHANNEL.
func NewTripayFromEnv() (*TripayProvider, error) {
	sandbox := strings.EqualFold(os.Getenv("TRIPAY_SANDBOX"), "true") || os.Getenv("TRIPAY_SANDBOX") == "1"
	return NewTripay(TripayConfig{
		APIKey:         os.Getenv("TRIPAY_API_KEY"),
		PrivateKey:     os.Getenv("TRIPAY_PRIVATE_KEY"),
		MerchantCode:   os.Getenv("TRIPAY_MERCHANT_CODE"),
		DefaultChannel: os.Getenv("TRIPAY_CHANNEL"),
		Sandbox:        sandbox,
	})
}

// Name returns the provider identifier.
func (p *TripayProvider) Name() string {
	return "tripay"
}

func (p *TripayProvider) signCreate(orderID string, amount int64) string {
	msg := p.merchantCode + orderID + strconv.FormatInt(amount, 10)
	mac := hmac.New(sha256.New, []byte(p.privateKey))
	_, _ = mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *TripayProvider) signPayload(payload []byte) string {
	mac := hmac.New(sha256.New, []byte(p.privateKey))
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *TripayProvider) resolveChannel(method PaymentMethod) string {
	switch method {
	case PaymentMethodQRIS:
		return "QRIS"
	case PaymentMethodBankTransfer:
		return "BRIVA"
	case PaymentMethodEWallet:
		return "OVO"
	case PaymentMethodConvenience:
		return "ALFAMART"
	default:
		return p.defaultChannel
	}
}

func mapTripayStatus(status string) PaymentStatus {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "PAID":
		return StatusSettled
	case "UNPAID":
		return StatusPending
	case "EXPIRED":
		return StatusExpired
	case "FAILED":
		return StatusFailed
	case "REFUND":
		return StatusCancelled
	default:
		return StatusPending
	}
}

type tripayItem struct {
	SKU      string `json:"sku,omitempty"`
	Name     string `json:"name"`
	Price    int64  `json:"price"`
	Quantity int    `json:"quantity"`
}

type tripayCreatePayload struct {
	Method        string       `json:"method"`
	MerchantRef   string       `json:"merchant_ref"`
	Amount        int64        `json:"amount"`
	CustomerName  string       `json:"customer_name"`
	CustomerEmail string       `json:"customer_email"`
	CustomerPhone string       `json:"customer_phone,omitempty"`
	OrderItems    []tripayItem `json:"order_items"`
	ReturnURL     string       `json:"return_url,omitempty"`
	Signature     string       `json:"signature"`
}

type tripayAPIResponse struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type tripayTxData struct {
	Reference   string `json:"reference"`
	MerchantRef string `json:"merchant_ref"`
	Amount      int64  `json:"amount"`
	Status      string `json:"status"`
	CheckoutURL string `json:"checkout_url"`
	ExpiredTime int64  `json:"expired_time"`
}

// CreatePayment initiates a closed payment transaction on Tripay.
func (p *TripayProvider) CreatePayment(ctx context.Context, req PaymentRequest) (*PaymentResponse, error) {
	if strings.TrimSpace(req.OrderID) == "" {
		return nil, errors.New("commerce/tripay: order_id is required")
	}
	amount := req.Amount.Minor
	if amount <= 0 && req.GrossAmount > 0 {
		amount = int64(req.GrossAmount)
	}
	if amount <= 0 {
		return nil, errors.New("commerce/tripay: amount must be positive")
	}

	items := make([]tripayItem, 0, len(req.Items))
	for _, it := range req.Items {
		price := it.UnitPrice.Minor
		if price <= 0 && it.Price > 0 {
			price = int64(it.Price)
		}
		qty := it.Quantity
		if qty <= 0 {
			qty = 1
		}
		items = append(items, tripayItem{
			SKU:      it.ID,
			Name:     it.Name,
			Price:    price,
			Quantity: qty,
		})
	}
	if len(items) == 0 {
		items = append(items, tripayItem{
			SKU:      req.OrderID,
			Name:     "Order " + req.OrderID,
			Price:    amount,
			Quantity: 1,
		})
	}

	customerName := strings.TrimSpace(req.Customer.FirstName + " " + req.Customer.LastName)
	if customerName == "" {
		customerName = "Customer"
	}

	body := tripayCreatePayload{
		Method:        p.resolveChannel(req.Method),
		MerchantRef:   req.OrderID,
		Amount:        amount,
		CustomerName:  customerName,
		CustomerEmail: req.Customer.Email,
		CustomerPhone: req.Customer.Phone,
		OrderItems:    items,
		ReturnURL:     req.CallbackURL,
		Signature:     p.signCreate(req.OrderID, amount),
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/transaction/create", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	var apiResp tripayAPIResponse
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return nil, fmt.Errorf("commerce/tripay: invalid response (%d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 || !apiResp.Success {
		return nil, fmt.Errorf("commerce/tripay: create failed (%d): %s", resp.StatusCode, apiResp.Message)
	}

	var data tripayTxData
	if err := json.Unmarshal(apiResp.Data, &data); err != nil {
		return nil, err
	}

	out := &PaymentResponse{
		OrderID:       data.MerchantRef,
		TransactionID: data.Reference,
		PaymentURL:    data.CheckoutURL,
		Status:        mapTripayStatus(data.Status),
		Amount:        Amount{Minor: data.Amount, Currency: "IDR"},
	}
	if data.ExpiredTime > 0 {
		out.ExpiryTime = time.Unix(data.ExpiredTime, 0).UTC()
	}
	return out, nil
}

// GetStatus queries transaction status by Tripay reference ID.
func (p *TripayProvider) GetStatus(ctx context.Context, reference string) (*PaymentResponse, error) {
	if strings.TrimSpace(reference) == "" {
		return nil, errors.New("commerce/tripay: reference is required")
	}
	endpoint := p.baseURL + "/transaction/detail?reference=" + url.QueryEscape(reference)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	var apiResp tripayAPIResponse
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return nil, fmt.Errorf("commerce/tripay: invalid status response (%d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode >= 400 || !apiResp.Success {
		return nil, fmt.Errorf("commerce/tripay: status failed (%d): %s", resp.StatusCode, apiResp.Message)
	}

	var data tripayTxData
	if err := json.Unmarshal(apiResp.Data, &data); err != nil {
		return nil, err
	}

	out := &PaymentResponse{
		OrderID:       data.MerchantRef,
		TransactionID: data.Reference,
		PaymentURL:    data.CheckoutURL,
		Status:        mapTripayStatus(data.Status),
		Amount:        Amount{Minor: data.Amount, Currency: "IDR"},
	}
	if data.ExpiredTime > 0 {
		out.ExpiryTime = time.Unix(data.ExpiredTime, 0).UTC()
	}
	return out, nil
}

type tripayWebhookPayload struct {
	Reference     string `json:"reference"`
	MerchantRef   string `json:"merchant_ref"`
	PaymentMethod string `json:"payment_method"`
	TotalAmount   int64  `json:"total_amount"`
	Status        string `json:"status"`
	Signature     string `json:"signature"`
}

// VerifyWebhook parses a Tripay webhook payload and verifies any embedded signature.
// Prefer VerifyWebhookSignature when validating the X-Callback-Signature HTTP header.
func (p *TripayProvider) VerifyWebhook(payload []byte) (*WebhookEvent, error) {
	var body tripayWebhookPayload
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, err
	}
	return p.VerifyWebhookSignature(payload, body.Signature)
}

// VerifyWebhookSignature validates the X-Callback-Signature header against the raw
// request body using constant-time HMAC-SHA256 comparison.
func (p *TripayProvider) VerifyWebhookSignature(payload []byte, signature string) (*WebhookEvent, error) {
	sig := strings.ToLower(strings.TrimSpace(signature))
	if sig == "" {
		return nil, ErrTripaySignature
	}
	expected := p.signPayload(payload)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return nil, ErrTripaySignature
	}

	var body tripayWebhookPayload
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, err
	}

	return &WebhookEvent{
		OrderID:           body.MerchantRef,
		TransactionID:     body.Reference,
		StatusCode:        body.Status,
		Amount:            Amount{Minor: body.TotalAmount, Currency: "IDR"},
		PaymentType:       body.PaymentMethod,
		TransactionStatus: mapTripayStatus(body.Status),
		SignatureKey:      sig,
		SignatureVerified: true,
		RawPayload:        payload,
	}, nil
}

// CancelPayment returns ErrTripayCancelUnsupported because Tripay closed payments expire automatically.
func (p *TripayProvider) CancelPayment(_ context.Context, _ string) error {
	return ErrTripayCancelUnsupported
}
