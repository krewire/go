// Package webhook provides outgoing webhook signing, signature verification,
// and retry-capable HTTP delivery.
package webhook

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
	"strconv"
	"strings"
	"time"
)

const (
	// SignatureHeader carries the timestamped HMAC-SHA256 signature.
	SignatureHeader = "X-Webhook-Signature"
	// EventHeader carries the event name.
	EventHeader = "X-Webhook-Event"
	// IDHeader carries the delivery/event identifier.
	IDHeader = "X-Webhook-ID"
)

// Endpoint defines a webhook destination and signing secret.
type Endpoint struct {
	URL    string
	Secret string
	Header http.Header
}

// Event describes an outgoing webhook payload.
type Event struct {
	ID      string
	Name    string
	Payload any
}

// Delivery records the outcome of dispatching an event.
type Delivery struct {
	Attempts   int
	StatusCode int
	Duration   time.Duration
	Body       []byte
	Err        error
}

// Options configures Dispatcher retries and HTTP client behavior.
type Options struct {
	Client     *http.Client
	MaxRetries int
	BaseDelay  time.Duration
	Now        func() time.Time
}

// Dispatcher sends signed webhook events with exponential backoff retries.
type Dispatcher struct {
	client     *http.Client
	maxRetries int
	baseDelay  time.Duration
	now        func() time.Time
}

// NewDispatcher constructs a Dispatcher with sensible defaults.
func NewDispatcher(opts Options) *Dispatcher {
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	baseDelay := opts.BaseDelay
	if baseDelay <= 0 {
		baseDelay = 100 * time.Millisecond
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Dispatcher{
		client:     client,
		maxRetries: opts.MaxRetries,
		baseDelay:  baseDelay,
		now:        now,
	}
}

// Sign computes a timestamped HMAC-SHA256 header value: "t=<unix>,v1=<hex>".
func Sign(secret string, payload []byte, ts time.Time) string {
	stamp := strconv.FormatInt(ts.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp))
	mac.Write([]byte("."))
	mac.Write(payload)
	return fmt.Sprintf("t=%s,v1=%s", stamp, hex.EncodeToString(mac.Sum(nil)))
}

// VerifySignature validates a SignatureHeader value in constant time within tolerance.
func VerifySignature(secret string, payload []byte, header string, tolerance time.Duration, now time.Time) error {
	var stampStr, sigHex string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			stampStr = v
		case "v1":
			sigHex = v
		}
	}
	if stampStr == "" || sigHex == "" {
		return errors.New("webhook: malformed signature header")
	}
	unix, err := strconv.ParseInt(stampStr, 10, 64)
	if err != nil {
		return errors.New("webhook: invalid signature timestamp")
	}
	ts := time.Unix(unix, 0)
	if tolerance > 0 {
		diff := now.Sub(ts)
		if diff < 0 {
			diff = -diff
		}
		if diff > tolerance {
			return errors.New("webhook: signature timestamp outside tolerance")
		}
	}
	got, err := hex.DecodeString(sigHex)
	if err != nil {
		return errors.New("webhook: invalid signature encoding")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stampStr))
	mac.Write([]byte("."))
	mac.Write(payload)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return errors.New("webhook: signature mismatch")
	}
	return nil
}

// Send marshals ev as JSON, signs it with ep.Secret, and delivers it with retries
// on network errors and 5xx / 429 responses.
func (d *Dispatcher) Send(ctx context.Context, ep Endpoint, ev Event) Delivery {
	start := d.now()
	if ep.URL == "" {
		return Delivery{Err: errors.New("webhook: empty endpoint URL")}
	}
	raw, err := json.Marshal(ev.Payload)
	if err != nil {
		return Delivery{Err: fmt.Errorf("webhook: marshal payload: %w", err)}
	}

	var del Delivery
	maxAttempts := d.maxRetries + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		del.Attempts = attempt
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(raw))
		if err != nil {
			del.Err = err
			break
		}
		req.Header.Set("Content-Type", "application/json")
		if ev.Name != "" {
			req.Header.Set(EventHeader, ev.Name)
		}
		if ev.ID != "" {
			req.Header.Set(IDHeader, ev.ID)
		}
		if ep.Secret != "" {
			req.Header.Set(SignatureHeader, Sign(ep.Secret, raw, d.now()))
		}
		for k, vals := range ep.Header {
			for _, v := range vals {
				req.Header.Add(k, v)
			}
		}

		resp, err := d.client.Do(req)
		if err != nil {
			del.Err = err
			del.StatusCode = 0
		} else {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			del.StatusCode = resp.StatusCode
			del.Body = body
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				del.Err = nil
				break
			}
			del.Err = fmt.Errorf("webhook: unexpected status %d", resp.StatusCode)
			if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				break
			}
		}

		if attempt < maxAttempts {
			delay := d.baseDelay << (attempt - 1)
			t := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				t.Stop()
				del.Err = ctx.Err()
				del.Duration = d.now().Sub(start)
				return del
			case <-t.C:
			}
		}
	}
	del.Duration = d.now().Sub(start)
	return del
}
