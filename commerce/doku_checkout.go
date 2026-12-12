package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/krewire/krewire/errs"
)

// DOKUChannelsKey is the PaymentRequest.Metadata key holding a comma-separated
// list of DOKU payment_method_types to offer (for example "QRIS,EMONEY_OVO").
// Without it, PaymentRequest.Method selects the enabled channels of that
// kind, and with neither every enabled channel is offered.
const DOKUChannelsKey = "doku.payment_method_types"

// dokuMethodPrefixes maps generic methods to DOKU payment_method_types
// prefixes, per https://developers.doku.com/accept-payments/doku-checkout/configuration/supported-payment-methods
var dokuMethodPrefixes = map[PaymentMethod][]string{
	PaymentMethodQRIS:         {"QRIS"},
	PaymentMethodBankTransfer: {"VIRTUAL_ACCOUNT_"},
	PaymentMethodCreditCard:   {"CREDIT_CARD"},
	PaymentMethodEWallet:      {"EMONEY_"},
	PaymentMethodConvenience:  {"ONLINE_TO_OFFLINE_"},
}

// channels resolves the requested DOKU channels against the allow-list,
// before any network call.
func (p *DOKUProvider) channels(req PaymentRequest) ([]string, error) {
	if list := req.Metadata[DOKUChannelsKey]; list != "" {
		var out []string
		for _, ch := range strings.Split(list, ",") {
			ch = strings.ToUpper(strings.TrimSpace(ch))
			if !p.enabled[ch] {
				return nil, fmt.Errorf("doku channel %q: %w", ch, ErrChannelNotEnabled)
			}
			out = append(out, ch)
		}
		return out, nil
	}
	if req.Method == "" {
		return nil, nil // payment_method_types omitted: DOKU shows every activated method
	}
	prefixes, ok := dokuMethodPrefixes[req.Method]
	if !ok {
		return nil, fmt.Errorf("payment method %q: %w", req.Method, ErrChannelNotEnabled)
	}
	var out []string
	for _, ch := range p.cfg.EnabledChannels {
		ch = strings.ToUpper(strings.TrimSpace(ch))
		for _, pre := range prefixes {
			if strings.HasPrefix(ch, pre) {
				out = append(out, ch)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("payment method %q: %w", req.Method, ErrChannelNotEnabled)
	}
	return out, nil
}

// Wire format of POST /checkout/v1/payment, from
// https://developers.doku.com/accept-payments/doku-checkout/integration-guide/backend-integration
type dokuCheckoutRequest struct {
	Order    dokuOrder     `json:"order"`
	Payment  dokuPayment   `json:"payment"`
	Customer *dokuCustomer `json:"customer,omitempty"`
}

type dokuOrder struct {
	Amount        json.Number    `json:"amount"`
	InvoiceNumber string         `json:"invoice_number"`
	Currency      string         `json:"currency"`
	CallbackURL   string         `json:"callback_url,omitempty"`
	LineItems     []dokuLineItem `json:"line_items,omitempty"`
}

type dokuLineItem struct {
	ID       string      `json:"id,omitempty"`
	Name     string      `json:"name"`
	Price    json.Number `json:"price"`
	Quantity int         `json:"quantity"`
	Category string      `json:"category,omitempty"`
}

type dokuPayment struct {
	PaymentDueDate     int      `json:"payment_due_date"`
	PaymentMethodTypes []string `json:"payment_method_types,omitempty"`
}

type dokuCustomer struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

type dokuCheckoutResponse struct {
	Response struct {
		Order struct {
			InvoiceNumber string `json:"invoice_number"`
		} `json:"order"`
		Payment struct {
			URL         string `json:"url"`
			TokenID     string `json:"token_id"`
			ExpiredDate string `json:"expired_date"`
		} `json:"payment"`
	} `json:"response"`
}

// CreatePayment creates a DOKU Checkout payment and returns its hosted
// payment URL. PaymentResponse.OrderID is the DOKU invoice_number (issued by
// InvoiceIDs when configured); keep it as OrderState.InvoiceID for Settle.
func (p *DOKUProvider) CreatePayment(ctx context.Context, req PaymentRequest) (*PaymentResponse, error) {
	if strings.TrimSpace(req.OrderID) == "" {
		return nil, errs.UsageError("order_id is required")
	}
	amount, err := req.ResolveAmount(RoundExact)
	if err != nil {
		return nil, err
	}
	if amount.Currency != CurrencyIDR {
		return nil, errs.UsageError("doku checkout: amount must be in IDR")
	}
	if amount.Minor <= 0 || amount.Minor > dokuMaxAmount {
		return nil, errs.UsageError("doku checkout: amount must be between 1 and 999999999999 rupiah")
	}
	channels, err := p.channels(req)
	if err != nil {
		return nil, err
	}
	invoice := req.OrderID
	if p.cfg.InvoiceIDs != nil {
		if invoice, err = p.cfg.InvoiceIDs.Issue(ctx, req.OrderID); err != nil {
			return nil, err
		}
	} else if len(invoice) > p.cfg.InvoiceMaxLength {
		return nil, errs.UsageError(fmt.Sprintf("doku checkout: order_id longer than %d characters; configure InvoiceIDs",
			p.cfg.InvoiceMaxLength))
	}
	body := dokuCheckoutRequest{
		Order: dokuOrder{Amount: json.Number(amount.Decimal()), InvoiceNumber: invoice, Currency: string(CurrencyIDR),
			CallbackURL: req.CallbackURL},
		Payment: dokuPayment{PaymentDueDate: p.cfg.PaymentDueMinutes, PaymentMethodTypes: channels},
	}
	var itemsTotal int64
	for _, it := range req.Items {
		price, err := it.ResolveUnitPrice(CurrencyIDR, RoundExact)
		if err != nil {
			return nil, err
		}
		if price.Currency != CurrencyIDR || price.Minor < 0 || it.Quantity <= 0 {
			return nil, errs.UsageError(fmt.Sprintf("doku checkout: item %s needs an IDR price and a positive quantity", it.ID))
		}
		if price.Minor > 0 && int64(it.Quantity) > (dokuMaxAmount-itemsTotal)/price.Minor {
			return nil, errs.UsageError("doku checkout: line items exceed the maximum amount")
		}
		itemsTotal += price.Minor * int64(it.Quantity)
		if itemsTotal > dokuMaxAmount {
			return nil, errs.UsageError("doku checkout: line items exceed the maximum amount")
		}
		body.Order.LineItems = append(body.Order.LineItems, dokuLineItem{ID: it.ID, Name: it.Name,
			Price: json.Number(price.Decimal()), Quantity: it.Quantity, Category: it.Category})
	}
	// DOKU: "Total price and quantity must match with the order.amount".
	if len(req.Items) > 0 && itemsTotal != amount.Minor {
		return nil, errs.UsageError(fmt.Sprintf("doku checkout: line items total %d differs from amount %d",
			itemsTotal, amount.Minor))
	}
	if c := req.Customer; c.Email != "" || c.FirstName != "" || c.Phone != "" {
		body.Customer = &dokuCustomer{Name: strings.TrimSpace(c.FirstName + " " + c.LastName), Email: c.Email, Phone: c.Phone}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, errs.FailureError("doku checkout: encode request failed")
	}
	var res dokuCheckoutResponse
	if err := p.checkoutCall(ctx, "create payment", http.MethodPost, dokuCheckoutPath, payload, &res); err != nil {
		return nil, err
	}
	out := &PaymentResponse{OrderID: invoice, PaymentURL: res.Response.Payment.URL, Token: res.Response.Payment.TokenID,
		Status: StatusPending, Amount: amount}
	// expired_date is yyyyMMddHHmmss in UTC+7 (backend-integration page).
	if t, err := time.ParseInLocation("20060102150405", res.Response.Payment.ExpiredDate,
		time.FixedZone("UTC+7", 7*60*60)); err == nil {
		out.ExpiryTime = t
	}
	if out.PaymentURL == "" {
		return nil, errs.FailureError("doku create payment: response has no payment URL")
	}
	return out, nil
}

// dokuOrderStatus is the body of the status API and of Checkout HTTP
// notifications, from https://developers.doku.com/get-started-with-doku-api/check-status-api/non-snap
// and https://developers.doku.com/get-started-with-doku-api/notification/http-notification-sample-non-snap
type dokuOrderStatus struct {
	Order struct {
		InvoiceNumber string          `json:"invoice_number"`
		Amount        json.RawMessage `json:"amount"`
		Status        string          `json:"status"`
	} `json:"order"`
	Transaction struct {
		Status            string `json:"status"`
		OriginalRequestID string `json:"original_request_id"`
	} `json:"transaction"`
	Channel struct {
		ID string `json:"id"`
	} `json:"channel"`
}

// amount parses order.amount, which DOKU sends as 150000, 150000.0 or "20000".
func (s dokuOrderStatus) amount() (Amount, error) {
	raw := strings.Trim(strings.TrimSpace(string(s.Order.Amount)), `"`)
	if raw == "" || raw == "null" {
		return Amount{}, nil
	}
	return ParseAmount(raw, CurrencyIDR, RoundExact)
}

// status maps transaction.status. FAILED stays pending: with Checkout the
// customer may retry another method, and DOKU says to ignore FAILED
// (https://developers.doku.com/get-started-with-doku-api/notification/best-practice).
func (s dokuOrderStatus) status() PaymentStatus {
	switch strings.ToUpper(s.Transaction.Status) {
	case "SUCCESS":
		return StatusSettled
	case "EXPIRED":
		return StatusExpired
	case "REFUNDED", "PARTIAL_REFUNDED", "VOIDED":
		return StatusCancelled
	}
	if strings.ToUpper(s.Order.Status) == "ORDER_EXPIRED" {
		return StatusExpired
	}
	return StatusPending
}

// GetStatus queries GET /orders/v1/status/{invoice_number}. Settle calls it
// before anything is marked paid.
func (p *DOKUProvider) GetStatus(ctx context.Context, orderID string) (*PaymentResponse, error) {
	st, err := p.orderStatus(ctx, orderID)
	p.statusMu.Lock()
	if err != nil {
		p.lastErr = err.Error()
	} else {
		p.lastOK, p.lastErr = p.cfg.Now(), ""
	}
	p.statusMu.Unlock()
	if err != nil {
		return nil, err
	}
	amount, err := st.amount()
	if err != nil {
		return nil, errs.FailureError("doku status: order.amount is not an integer rupiah amount")
	}
	return &PaymentResponse{OrderID: st.Order.InvoiceNumber, TransactionID: st.Transaction.OriginalRequestID,
		Status: st.status(), Amount: amount}, nil
}

func (p *DOKUProvider) orderStatus(ctx context.Context, orderID string) (dokuOrderStatus, error) {
	var st dokuOrderStatus
	if strings.TrimSpace(orderID) == "" {
		return st, errs.UsageError("order_id is required")
	}
	err := p.checkoutCall(ctx, "status", http.MethodGet, dokuStatusPath+url.PathEscape(orderID), nil, &st)
	return st, err
}

// CancelPayment cancels an unpaid Checkout order with POST
// /checkout/v3/cancellations. DOKU supports this only for VA (not every bank)
// and QRIS, after "Order Cancellation" is enabled in the dashboard. The
// original_request_id is taken from the status API (verify against provider
// docs that it is the value the cancel API expects).
func (p *DOKUProvider) CancelPayment(ctx context.Context, orderID string) error {
	st, err := p.orderStatus(ctx, orderID)
	if err != nil {
		return err
	}
	body := map[string]any{
		"order":   map[string]string{"invoice_number": orderID},
		"payment": map[string]string{"original_request_id": st.Transaction.OriginalRequestID},
		"note":    "cancelled by merchant",
	}
	payload, _ := json.Marshal(body)
	return p.checkoutCall(ctx, "cancel", http.MethodPost, dokuCancelPath, payload, nil)
}

// checkoutCall sends a non-SNAP request signed with DOKUCheckoutSignature.
func (p *DOKUProvider) checkoutCall(ctx context.Context, op, method, path string, body []byte, out any) error {
	reqID, err := p.requestID()
	if err != nil {
		return err
	}
	// Request-Timestamp: ISO 8601 in UTC, e.g. 2020-09-22T01:51:00Z.
	ts := p.cfg.Now().UTC().Format("2006-01-02T15:04:05Z")
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, rd)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("doku %s: build request failed", op))
	}
	req.Header.Set("Client-Id", p.cfg.ClientID)
	req.Header.Set("Request-Id", reqID)
	req.Header.Set("Request-Timestamp", ts)
	req.Header.Set("Signature", DOKUCheckoutSignature(p.cfg.SecretKey, p.cfg.ClientID, reqID, ts, method, req.URL.EscapedPath(), body))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return p.send(req, op, out)
}
