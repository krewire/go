package commercetest

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/api/commerce"
)

// DOKUOrder is an order held by DOKUServer.
type DOKUOrder struct {
	InvoiceNumber string
	RequestID     string
	Amount        int64
	Status        string // DOKU transaction.status, e.g. PENDING or SUCCESS
	Channels      []string
	Cancelled     bool
}

// DOKUServer is a DOKU-shaped fake API on Server. It checks Checkout request
// signatures with SecretKey and SNAP token signatures with PublicKey, and
// serves create payment, order status, cancellation and the SNAP B2B token.
type DOKUServer struct {
	*Server
	ClientID, SecretKey string
	PublicKey           *rsa.PublicKey
	// TokenTTL is expiresIn of issued SNAP tokens (default 900 seconds).
	TokenTTL int

	mu         sync.Mutex
	orders     map[string]*DOKUOrder
	tokens     []string
	rejectAuth bool
}

// NewDOKUServer starts a fake DOKU API closed when t finishes.
func NewDOKUServer(t testing.TB, clientID, secretKey string, pub *rsa.PublicKey) *DOKUServer {
	s := &DOKUServer{Server: NewServer(t), ClientID: clientID, SecretKey: secretKey, PublicKey: pub, TokenTTL: 900,
		orders: map[string]*DOKUOrder{}}
	s.Handle("POST /checkout/v1/payment", s.create)
	s.Handle("GET /orders/v1/status/{invoice}", s.status)
	s.Handle("POST /checkout/v3/cancellations", s.cancel)
	s.Handle("POST /authorization/v1/access-token/b2b", s.token)
	return s
}

func (s *DOKUServer) checkSignature(w http.ResponseWriter, r *http.Request, body []byte) bool {
	want := commerce.DOKUCheckoutSignature(s.SecretKey, s.ClientID, r.Header.Get("Request-Id"),
		r.Header.Get("Request-Timestamp"), r.Method, r.URL.EscapedPath(), body)
	if r.Header.Get("Client-Id") != s.ClientID || r.Header.Get("Signature") != want {
		WriteJSON(w, http.StatusUnauthorized, map[string]any{"error_messages": []string{"invalid signature"}})
		return false
	}
	return true
}

func (s *DOKUServer) create(w http.ResponseWriter, r *http.Request) {
	var body bytes.Buffer
	_, _ = body.ReadFrom(r.Body)
	if !s.checkSignature(w, r, body.Bytes()) {
		return
	}
	var req struct {
		Order struct {
			Amount        int64  `json:"amount"`
			InvoiceNumber string `json:"invoice_number"`
		} `json:"order"`
		Payment struct {
			Types []string `json:"payment_method_types"`
		} `json:"payment"`
	}
	if err := json.Unmarshal(body.Bytes(), &req); err != nil || req.Order.InvoiceNumber == "" || req.Order.Amount <= 0 {
		WriteJSON(w, http.StatusBadRequest, map[string]any{"error_messages": []string{"order.invoice_number must be filled"}})
		return
	}
	s.mu.Lock()
	s.orders[req.Order.InvoiceNumber] = &DOKUOrder{InvoiceNumber: req.Order.InvoiceNumber,
		RequestID: r.Header.Get("Request-Id"), Amount: req.Order.Amount, Status: "PENDING", Channels: req.Payment.Types}
	s.mu.Unlock()
	WriteJSON(w, http.StatusOK, map[string]any{"message": []string{"SUCCESS"}, "response": map[string]any{
		"order": map[string]any{"amount": fmt.Sprint(req.Order.Amount), "invoice_number": req.Order.InvoiceNumber},
		"payment": map[string]any{"url": s.URL + "/checkout-link-v2/" + req.Order.InvoiceNumber,
			"token_id": "tok-" + req.Order.InvoiceNumber, "expired_date": "20261211120000"},
		"headers": map[string]any{"signature": r.Header.Get("Signature")},
	}})
}

func (s *DOKUServer) status(w http.ResponseWriter, r *http.Request) {
	if !s.checkSignature(w, r, nil) {
		return
	}
	s.mu.Lock()
	o, ok := s.orders[r.PathValue("invoice")]
	var cp DOKUOrder
	if ok {
		cp = *o
	}
	s.mu.Unlock()
	if !ok {
		WriteJSON(w, http.StatusNotFound, map[string]any{"error_messages": []string{"Not Found"}})
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"order":       map[string]any{"invoice_number": cp.InvoiceNumber, "amount": cp.Amount},
		"transaction": map[string]any{"status": cp.Status, "original_request_id": cp.RequestID},
		"channel":     map[string]any{"id": "QRIS"},
	})
}

func (s *DOKUServer) cancel(w http.ResponseWriter, r *http.Request) {
	var body bytes.Buffer
	_, _ = body.ReadFrom(r.Body)
	if !s.checkSignature(w, r, body.Bytes()) {
		return
	}
	var req struct {
		Order struct {
			InvoiceNumber string `json:"invoice_number"`
		} `json:"order"`
		Payment struct {
			OriginalRequestID string `json:"original_request_id"`
		} `json:"payment"`
	}
	_ = json.Unmarshal(body.Bytes(), &req)
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[req.Order.InvoiceNumber]
	if !ok || o.RequestID != req.Payment.OriginalRequestID {
		WriteJSON(w, http.StatusBadRequest, map[string]any{"error_messages": []string{"order not found"}})
		return
	}
	o.Cancelled = true
	WriteJSON(w, http.StatusOK, map[string]any{"message": []string{"SUCCESS"}})
}

func (s *DOKUServer) token(w http.ResponseWriter, r *http.Request) {
	ts := r.Header.Get("X-TIMESTAMP")
	sig, err := base64.StdEncoding.DecodeString(r.Header.Get("X-SIGNATURE"))
	sum := sha256.Sum256([]byte(r.Header.Get("X-CLIENT-KEY") + "|" + ts))
	s.mu.Lock()
	reject := s.rejectAuth
	s.mu.Unlock()
	if reject || err != nil || r.Header.Get("X-CLIENT-KEY") != s.ClientID || s.PublicKey == nil ||
		rsa.VerifyPKCS1v15(s.PublicKey, crypto.SHA256, sum[:], sig) != nil {
		WriteJSON(w, http.StatusUnauthorized, map[string]any{"responseCode": "4017300", "responseMessage": "Unauthorized. Signature"})
		return
	}
	if _, err := time.Parse(time.RFC3339, ts); err != nil {
		WriteJSON(w, http.StatusBadRequest, map[string]any{"responseCode": "4007301", "responseMessage": "Invalid field format [X-TIMESTAMP]"})
		return
	}
	s.mu.Lock()
	tok := fmt.Sprintf("snap-token-%d", len(s.tokens)+1)
	s.tokens = append(s.tokens, tok)
	ttl := s.TokenTTL
	s.mu.Unlock()
	WriteJSON(w, http.StatusOK, map[string]any{"responseCode": "2007300", "responseMessage": "Successful",
		"accessToken": tok, "tokenType": "Bearer", "expiresIn": ttl, "additionalInfo": ""})
}

// Order returns a copy of the order with invoice number inv.
func (s *DOKUServer) Order(inv string) (DOKUOrder, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[inv]
	if !ok {
		return DOKUOrder{}, false
	}
	return *o, true
}

// SetStatus sets transaction.status of an existing order (e.g. "SUCCESS").
func (s *DOKUServer) SetStatus(inv, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.orders[inv]; ok {
		o.Status = status
	}
}

// RejectAuth makes the SNAP token endpoint answer 401.
func (s *DOKUServer) RejectAuth(reject bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejectAuth = reject
}

// Tokens returns the SNAP access tokens issued so far.
func (s *DOKUServer) Tokens() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.tokens...)
}

// CheckoutNotification returns a signed Checkout HTTP notification as DOKU
// would POST it to path.
func (s *DOKUServer) CheckoutNotification(path, invoice, status string, amount int64) *http.Request {
	body := fmt.Sprintf(`{"order":{"invoice_number":%q,"amount":%d},"transaction":{"status":%q,`+
		`"date":"2026-12-11T03:24:23Z","original_request_id":"req-1"},"service":{"id":"QRIS"},"channel":{"id":"QRIS"}}`,
		invoice, amount, status)
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Client-Id", s.ClientID)
	r.Header.Set("Request-Id", "notif-1")
	r.Header.Set("Request-Timestamp", "2026-12-11T03:24:30Z")
	r.Header.Set("Signature", commerce.DOKUCheckoutSignature(s.SecretKey, s.ClientID, "notif-1",
		"2026-12-11T03:24:30Z", http.MethodPost, path, []byte(body)))
	return r
}

// SNAPNotification returns a SNAP notification (body is the JSON payload,
// for example a VA payment with trxId and paidAmount) signed with secret and
// bearer token as DOKU would POST it to path.
func SNAPNotification(path, secret, token string, body []byte) *http.Request {
	ts := "2026-12-11T10:39:01+07:00"
	sig, err := commerce.DOKUSNAPSymmetricSignature(secret, http.MethodPost, path, token, ts, body)
	if err != nil {
		panic(err)
	}
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-TIMESTAMP", ts)
	r.Header.Set("X-SIGNATURE", sig)
	r.Header.Set("X-PARTNER-ID", "partner")
	r.Header.Set("X-EXTERNAL-ID", "123456789")
	r.Header.Set("CHANNEL-ID", "H2H")
	r.Header.Set("Content-Type", "application/json")
	return r
}

// DOKUTokenRequest returns the request DOKU sends to the merchant Token URL
// before SNAP notifications: X-CLIENT-KEY, X-TIMESTAMP and X-SIGNATURE =
// Base64(SHA256withRSA(dokuKey, clientKey + "|" + timestamp)).
func DOKUTokenRequest(path, clientKey string, dokuKey *rsa.PrivateKey, ts time.Time) *http.Request {
	stamp := ts.UTC().Format("2006-01-02T15:04:05Z")
	sig, err := commerce.DOKUSNAPTokenSignature(dokuKey, clientKey, stamp)
	if err != nil {
		panic(err)
	}
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"grantType":"client_credentials"}`))
	r.Header.Set("X-CLIENT-KEY", clientKey)
	r.Header.Set("X-TIMESTAMP", stamp)
	r.Header.Set("X-SIGNATURE", sig)
	r.Header.Set("Content-Type", "application/json")
	return r
}
