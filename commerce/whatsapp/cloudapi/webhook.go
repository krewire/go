package cloudapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/krewire/krewire/commerce/whatsapp"
)

// SignatureHeader carries the payload signature.
const SignatureHeader = "X-Hub-Signature-256"

// Sign returns the X-Hub-Signature-256 value for body: "sha256=" and the
// hex HMAC-SHA256 of the raw body keyed with the app secret.
func Sign(appSecret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(appSecret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// Handshake implements whatsapp.Webhook: a GET with hub.mode=subscribe and
// the configured verify token is answered 200 with hub.challenge; any other
// GET carrying hub.mode is answered 403. Requests without hub.mode are not
// handshakes.
func (c *Client) Handshake(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	if r.Method != http.MethodGet || !q.Has("hub.mode") {
		return false
	}
	tok := q.Get("hub.verify_token")
	if c.cfg.VerifyToken == "" || q.Get("hub.mode") != "subscribe" ||
		subtle.ConstantTimeCompare([]byte(tok), []byte(c.cfg.VerifyToken)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return true
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(q.Get("hub.challenge")))
	return true
}

type payload struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				Metadata struct {
					PhoneNumberID string `json:"phone_number_id"`
				} `json:"metadata"`
				Contacts []struct {
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
					WaID string `json:"wa_id"`
				} `json:"contacts"`
				Messages []struct {
					From string `json:"from"`
					// FromUserID identifies a user whose phone is withheld.
					FromUserID string `json:"from_user_id"`
					ID         string `json:"id"`
					Timestamp  string `json:"timestamp"`
					Type       string `json:"type"`
					Text       struct {
						Body string `json:"body"`
					} `json:"text"`
					Button struct {
						Text string `json:"text"`
					} `json:"button"`
					Interactive struct {
						ButtonReply struct {
							Title string `json:"title"`
						} `json:"button_reply"`
						ListReply struct {
							Title string `json:"title"`
						} `json:"list_reply"`
					} `json:"interactive"`
				} `json:"messages"`
				Statuses []struct {
					ID          string `json:"id"`
					Status      string `json:"status"`
					Timestamp   string `json:"timestamp"`
					RecipientID string `json:"recipient_id"`
					Errors      []struct {
						Code      int    `json:"code"`
						Title     string `json:"title"`
						ErrorData struct {
							Details string `json:"details"`
						} `json:"error_data"`
					} `json:"errors"`
				} `json:"statuses"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// Parse implements whatsapp.Webhook. It verifies X-Hub-Signature-256 over
// the raw body before decoding anything (no app secret: always rejected),
// then returns message and status events of "messages" changes; other
// fields are ignored.
func (c *Client) Parse(r *http.Request, body []byte) ([]whatsapp.Event, error) {
	got := r.Header.Get(SignatureHeader)
	if c.cfg.AppSecret == "" || !strings.HasPrefix(got, "sha256=") ||
		!hmac.Equal([]byte(strings.ToLower(got)), []byte(Sign(c.cfg.AppSecret, body))) {
		return nil, whatsapp.ErrSignature
	}
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("cloudapi: decode webhook: %w", err)
	}
	if p.Object != "whatsapp_business_account" {
		return nil, fmt.Errorf("cloudapi: unexpected webhook object %q", p.Object)
	}
	var out []whatsapp.Event
	for _, e := range p.Entry {
		for _, ch := range e.Changes {
			if ch.Field != "messages" {
				continue
			}
			v := ch.Value
			names := map[string]string{}
			for _, ct := range v.Contacts {
				names[ct.WaID] = ct.Profile.Name
			}
			for _, m := range v.Messages {
				if m.ID == "" {
					continue
				}
				text, from := m.Text.Body, plus(m.From)
				if from == "" {
					from = m.FromUserID
				}
				for _, alt := range []string{m.Button.Text, m.Interactive.ButtonReply.Title, m.Interactive.ListReply.Title} {
					if text == "" {
						text = alt
					}
				}
				out = append(out, whatsapp.Event{Kind: whatsapp.EventMessage, Provider: Provider, Sender: v.Metadata.PhoneNumberID,
					ID: m.ID, From: from, ContactName: names[m.From], Type: m.Type, Text: text, At: unix(m.Timestamp)})
			}
			for _, s := range v.Statuses {
				if s.ID == "" {
					continue
				}
				ev := whatsapp.Event{Kind: whatsapp.EventStatus, Provider: Provider, Sender: v.Metadata.PhoneNumberID,
					ID: s.ID, Status: whatsapp.DeliveryState(s.Status), Recipient: plus(s.RecipientID), At: unix(s.Timestamp)}
				if len(s.Errors) > 0 {
					ev.OptedOut = s.Errors[0].Code == codeStoppedMarketing
					ev.ErrorCode = strconv.Itoa(s.Errors[0].Code)
					ev.ErrorText = strings.TrimSuffix(s.Errors[0].Title+": "+s.Errors[0].ErrorData.Details, ": ")
				}
				out = append(out, ev)
			}
		}
	}
	return out, nil
}

// plus turns a wa_id (digits with country code) into E.164.
func plus(waID string) string {
	if waID == "" || strings.HasPrefix(waID, "+") {
		return waID
	}
	return "+" + waID
}

func unix(ts string) time.Time {
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}
