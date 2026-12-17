// Package whatsapptest is a fake of the WhatsApp Business Platform Cloud API
// for tests without network access: an httptest server for the send and
// phone-number endpoints with fault injection, and builders for signed
// inbound webhooks (messages and delivery statuses).
package whatsapptest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Sent is one message accepted by the fake.
type Sent struct {
	PhoneNumberID string
	ID            string // wamid returned to the caller
	To            string
	Type          string
	Body          map[string]any
	Header        http.Header
}

// Fault is an injected API failure.
type Fault struct {
	HTTPStatus int    // default 400 when Code is set, else 503
	Code       int    // Cloud API error code; 0 sends no error object
	Message    string // error message
	Disconnect bool   // drop the connection without a response
}

// Server fakes the Cloud API. Point cloudapi.Config.APIBase at URL.
type Server struct {
	*httptest.Server
	mu          sync.Mutex
	token       string
	phoneStatus string
	seq         int
	sent        []Sent
	faults      []Fault
	down        bool
}

// NewServer starts a fake that is closed when t finishes.
func NewServer(t testing.TB) *Server {
	s := &Server{phoneStatus: "CONNECTED"}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// FailNext queues faults for the next requests, in order.
func (s *Server) FailNext(f ...Fault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = append(s.faults, f...)
}

// SetToken sets the expected bearer token; empty accepts any.
func (s *Server) SetToken(tok string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = tok
}

// SetPhoneStatus sets the number's status (default CONNECTED).
func (s *Server) SetPhoneStatus(st string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phoneStatus = st
}

// SetDown makes every request drop its connection (down) or not.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// Sent returns a copy of the accepted messages.
func (s *Server) Sent() []Sent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Sent(nil), s.sent...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var f *Fault
	if s.down {
		f = &Fault{Disconnect: true}
	} else if len(s.faults) > 0 {
		f = &s.faults[0]
		s.faults = s.faults[1:]
	}
	token, phoneStatus := s.token, s.phoneStatus
	s.mu.Unlock()
	if f != nil {
		fail(w, *f)
		return
	}
	if token != "" && r.Header.Get("Authorization") != "Bearer "+token {
		writeErr(w, http.StatusUnauthorized, 190, "Error validating access token")
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // version, phone id[, messages]
	switch {
	case r.Method == http.MethodPost && len(parts) == 3 && parts[2] == "messages":
		s.send(w, r, parts[1])
	case r.Method == http.MethodGet && len(parts) == 2:
		writeJSON(w, http.StatusOK, map[string]any{"id": parts[1], "status": phoneStatus,
			"quality_rating": "GREEN", "display_phone_number": "+62 811 0000 1111"})
	default:
		writeErr(w, http.StatusBadRequest, 100, "Unsupported request")
	}
}

func (s *Server) send(w http.ResponseWriter, r *http.Request, phoneID string) {
	var body map[string]any
	raw, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(raw, &body); err != nil || body["messaging_product"] != "whatsapp" {
		writeErr(w, http.StatusBadRequest, 100, "Invalid parameter")
		return
	}
	to, _ := body["to"].(string)
	typ, _ := body["type"].(string)
	if to == "" {
		writeErr(w, http.StatusBadRequest, 100, "The parameter to is required.")
		return
	}
	if _, ok := body[typ]; !ok {
		writeErr(w, http.StatusBadRequest, 100, "Missing "+typ+" object")
		return
	}
	s.mu.Lock()
	s.seq++
	id := "wamid.fake" + strconv.Itoa(s.seq)
	s.sent = append(s.sent, Sent{PhoneNumberID: phoneID, ID: id, To: to, Type: typ, Body: body, Header: r.Header.Clone()})
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"messaging_product": "whatsapp",
		"contacts": []map[string]string{{"input": to, "wa_id": strings.TrimPrefix(to, "+")}},
		"messages": []map[string]string{{"id": id}}})
}

func fail(w http.ResponseWriter, f Fault) {
	if f.Disconnect {
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				_ = c.Close()
				return
			}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	st := f.HTTPStatus
	if st == 0 {
		st = http.StatusServiceUnavailable
		if f.Code != 0 {
			st = http.StatusBadRequest
		}
	}
	if f.Code == 0 {
		w.WriteHeader(st)
		return
	}
	writeErr(w, st, f.Code, f.Message)
}

func writeErr(w http.ResponseWriter, status, code int, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": msg, "type": "OAuthException", "code": code,
		"error_data": map[string]string{"messaging_product": "whatsapp", "details": msg}, "fbtrace_id": "fake"}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Inbound builds a "messages" webhook payload with one text message from a
// contact (wa_id digits, without "+").
func Inbound(phoneNumberID, from, name, id, text string, at time.Time) []byte {
	return envelope(phoneNumberID, map[string]any{
		"contacts": []any{map[string]any{"profile": map[string]string{"name": name}, "wa_id": from}},
		"messages": []any{map[string]any{"from": from, "id": id, "timestamp": ts(at), "type": "text",
			"text": map[string]string{"body": text}}},
	})
}

// Status builds a "messages" webhook payload with one delivery status. A
// non-zero errCode adds an errors[] entry (used with status "failed").
func Status(phoneNumberID, id, status, recipient string, errCode int, at time.Time) []byte {
	st := map[string]any{"id": id, "status": status, "timestamp": ts(at), "recipient_id": recipient}
	if errCode != 0 {
		st["errors"] = []any{map[string]any{"code": errCode, "title": "fake failure",
			"error_data": map[string]string{"details": "injected by whatsapptest"}}}
	}
	return envelope(phoneNumberID, map[string]any{"statuses": []any{st}})
}

func envelope(phoneNumberID string, value map[string]any) []byte {
	value["messaging_product"] = "whatsapp"
	value["metadata"] = map[string]string{"display_phone_number": "6281100001111", "phone_number_id": phoneNumberID}
	b, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []any{map[string]any{
		"id": "WABA_ID", "changes": []any{map[string]any{"field": "messages", "value": value}}}}})
	return b
}

func ts(t time.Time) string { return fmt.Sprint(t.Unix()) }

// Signature is the X-Hub-Signature-256 value Meta sends for body.
func Signature(appSecret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(appSecret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// WebhookRequest builds a signed POST of body to target, as Meta delivers it.
func WebhookRequest(target, appSecret string, body []byte) *http.Request {
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Hub-Signature-256", Signature(appSecret, body))
	return r
}
