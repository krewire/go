package commercetest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/krewire/krewire/commerce"
)

// XenditSession is a Payment Session held by XenditServer.
type XenditSession struct {
	ID          string
	ReferenceID string
	Amount      string // decimal as sent, e.g. "150000"
	Currency    string
	Status      string // ACTIVE, COMPLETED, EXPIRED or CANCELED (or anything, to test unknown statuses)
	PaymentID   string
	Channels    []string
	Body        map[string]any
}

// XenditServer is a Xendit-shaped fake API on Server. It checks basic auth
// (secret key as username, empty password) and serves create, get and cancel
// session and create refund, with Xendit's error_code/message bodies.
type XenditServer struct {
	*Server
	SecretKey string
	// LinkHost is the host of payment_link_url (default checkout-staging.xendit.co).
	LinkHost string

	mu       sync.Mutex
	seq      int
	sessions map[string]*XenditSession
	refunds  map[string]map[string]any // by reference_id
}

// NewXenditServer starts a fake Xendit API closed when t finishes.
func NewXenditServer(t testing.TB, secretKey string) *XenditServer {
	s := &XenditServer{Server: NewServer(t), SecretKey: secretKey, LinkHost: "checkout-staging.xendit.co",
		sessions: map[string]*XenditSession{}, refunds: map[string]map[string]any{}}
	s.Handle("POST /sessions", s.create)
	s.Handle("GET /sessions/{id}", s.get)
	s.Handle("POST /sessions/{id}/cancel", s.cancel)
	s.Handle("POST /v3/refunds", s.refund)
	return s
}

func xenditErr(w http.ResponseWriter, status int, code, msg string) {
	WriteJSON(w, status, map[string]string{"error_code": code, "message": msg})
}

func (s *XenditServer) auth(w http.ResponseWriter, r *http.Request) bool {
	user, pass, ok := r.BasicAuth()
	if !ok || user != s.SecretKey || pass != "" {
		xenditErr(w, http.StatusUnauthorized, "INVALID_API_KEY", "API key is not authorized for this API")
		return false
	}
	return true
}

func (s *XenditServer) json(sess *XenditSession) map[string]any {
	out := map[string]any{"payment_session_id": sess.ID, "reference_id": sess.ReferenceID, "session_type": "PAY",
		"mode": "PAYMENT_LINK", "status": sess.Status, "amount": json.Number(sess.Amount), "currency": sess.Currency,
		"country": "ID", "expires_at": "2026-12-12T10:30:00Z",
		"payment_link_url": "https://" + s.LinkHost + "/sessions/" + sess.ID}
	if sess.PaymentID != "" {
		out["payment_id"] = sess.PaymentID
	}
	return out
}

func (s *XenditServer) create(w http.ResponseWriter, r *http.Request) {
	if !s.auth(w, r) {
		return
	}
	var body map[string]any
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		xenditErr(w, 400, "API_VALIDATION_ERROR", "invalid JSON")
		return
	}
	for _, f := range []string{"reference_id", "currency", "amount", "country", "session_type", "mode"} {
		if _, ok := body[f]; !ok {
			xenditErr(w, 400, "API_VALIDATION_ERROR", f+" is required")
			return
		}
	}
	amount, ok := body["amount"].(json.Number)
	if !ok || strings.Contains(amount.String(), ".") && body["currency"] == "IDR" {
		xenditErr(w, 400, "INVALID_AMOUNT", "amount must be a number")
		return
	}
	s.mu.Lock()
	s.seq++
	sess := &XenditSession{ID: fmt.Sprintf("ps-%024x", s.seq), ReferenceID: fmt.Sprint(body["reference_id"]),
		Amount: amount.String(), Currency: fmt.Sprint(body["currency"]), Status: "ACTIVE", Body: body}
	if chs, ok := body["allowed_payment_channels"].([]any); ok {
		for _, c := range chs {
			sess.Channels = append(sess.Channels, fmt.Sprint(c))
		}
	}
	s.sessions[sess.ID] = sess
	out := s.json(sess)
	s.mu.Unlock()
	WriteJSON(w, http.StatusCreated, out)
}

func (s *XenditServer) get(w http.ResponseWriter, r *http.Request) {
	if !s.auth(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[r.PathValue("id")]
	if !ok {
		xenditErr(w, 404, "NOT_FOUND", "Session not found")
		return
	}
	WriteJSON(w, 200, s.json(sess))
}

func (s *XenditServer) cancel(w http.ResponseWriter, r *http.Request) {
	if !s.auth(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[r.PathValue("id")]
	switch {
	case !ok:
		xenditErr(w, 404, "NOT_FOUND", "Session not found")
	case sess.Status != "ACTIVE":
		xenditErr(w, 422, "INVALID_SESSION_STATUS", "Session status is "+sess.Status+", expecting ACTIVE")
	default:
		sess.Status = "CANCELED"
		WriteJSON(w, 200, s.json(sess))
	}
}

func (s *XenditServer) refund(w http.ResponseWriter, r *http.Request) {
	if !s.auth(w, r) {
		return
	}
	if r.Header.Get("api-version") != commerce.DefaultXenditRefundAPIVersion {
		xenditErr(w, 400, "API_VALIDATION_ERROR", "api-version header is required")
		return
	}
	var body map[string]any
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	_ = dec.Decode(&body)
	ref, _ := body["reference_id"].(string)
	pay, _ := body["payment_id"].(string)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.refunds[ref]; dup {
		xenditErr(w, 409, "DUPLICATE_ERROR", "reference_id already used")
		return
	}
	var sess *XenditSession
	for _, v := range s.sessions {
		if v.PaymentID != "" && v.PaymentID == pay {
			sess = v
		}
	}
	if sess == nil {
		xenditErr(w, 404, "DATA_NOT_FOUND", "payment not found")
		return
	}
	if strings.HasPrefix(pay, "py-norefund") {
		xenditErr(w, 400, "REFUND_NOT_SUPPORTED", "channel does not support refunds")
		return
	}
	amount, ok := body["amount"].(json.Number)
	if !ok {
		amount = json.Number(sess.Amount)
	}
	out := map[string]any{"refund_id": fmt.Sprintf("rfd-%08x-0000-0000-0000-000000000000", len(s.refunds)+1),
		"reference_id": ref, "payment_id": pay, "status": "SUCCEEDED", "amount": amount, "currency": sess.Currency,
		"reason": body["reason"]}
	s.refunds[ref] = out
	WriteJSON(w, 200, out)
}

// lookup finds a session by payment_session_id or, for tests that only know
// the merchant's order ID, the newest one with that reference_id. The HTTP
// handlers accept session IDs only, as Xendit documents.
func (s *XenditServer) lookup(id string) (*XenditSession, bool) {
	if sess, ok := s.sessions[id]; ok {
		return sess, true
	}
	for i := s.seq; i > 0; i-- {
		if sess := s.sessions[fmt.Sprintf("ps-%024x", i)]; sess != nil && sess.ReferenceID == id {
			return sess, true
		}
	}
	return nil, false
}

// Session returns a copy of the session with id (session ID or reference_id).
func (s *XenditServer) Session(id string) (XenditSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.lookup(id)
	if !ok {
		return XenditSession{}, false
	}
	return *sess, true
}

// SetStatus sets the status GET /sessions/{id} reports. COMPLETED also
// assigns a payment_id ("py-…") when none is set.
func (s *XenditServer) SetStatus(id, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.lookup(id); ok {
		sess.Status = status
		if status == "COMPLETED" && sess.PaymentID == "" {
			sess.PaymentID = "py-" + strings.TrimPrefix(sess.ID, "ps-")
		}
	}
}

// SetPaymentID overrides the session's payment_id.
func (s *XenditServer) SetPaymentID(id, paymentID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.lookup(id); ok {
		sess.PaymentID = paymentID
	}
}

// Notification builds the session webhook request Xendit would POST for
// session id, with the x-callback-token header set to token. The body's
// status is the session's current status unless status is non-empty.
func (s *XenditServer) Notification(token, event, id, status string) *http.Request {
	s.mu.Lock()
	data := map[string]any{"payment_session_id": id, "session_type": "PAY", "mode": "PAYMENT_LINK"}
	if sess, ok := s.lookup(id); ok {
		data["payment_session_id"], data["reference_id"], data["status"] = sess.ID, sess.ReferenceID, sess.Status
		if sess.PaymentID != "" {
			data["payment_id"] = sess.PaymentID
		}
	}
	s.mu.Unlock()
	if status != "" {
		data["status"] = status
	}
	body, _ := json.Marshal(map[string]any{"event": event, "business_id": "biz-test",
		"created": "2026-12-12T10:00:00Z", "data": data})
	r := httptest.NewRequest(http.MethodPost, "/payments/xendit", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set(commerce.XenditCallbackTokenHeader, token)
	}
	return r
}
