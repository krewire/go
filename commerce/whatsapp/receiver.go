package whatsapp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/krewire/krewire/commerce"
)

// DefaultMaxWebhookBytes bounds an inbound webhook body. Meta documents
// payloads of up to 3 MB for the Cloud API.
const DefaultMaxWebhookBytes = 3 << 20

// Sink applies one inbound event, for example Inbox.Ingest.
type Sink func(ctx context.Context, e Event) error

// Receiver is the http.Handler for a provider webhook URL. It answers the
// provider handshake, rejects unauthenticated bodies with 401, and applies
// each event once: an event's Key is claimed in Processed before Sink runs
// and released again when Sink fails, so the provider's retry is applied
// later. Any failure answers 500 so the provider retries; duplicates and
// successes answer 200.
type Receiver struct {
	Webhook   Webhook
	Processed commerce.ProcessedStore
	Sink      Sink
	// MaxBytes bounds the body; zero means DefaultMaxWebhookBytes.
	MaxBytes int64
	Logger   *slog.Logger
}

// ServeHTTP implements http.Handler.
func (rc *Receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if rc.Webhook.Handshake(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := rc.MaxBytes
	if limit <= 0 {
		limit = DefaultMaxWebhookBytes
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	events, err := rc.Webhook.Parse(r, body)
	if errors.Is(err, ErrSignature) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	if _, err := rc.Apply(r.Context(), events); err != nil {
		rc.log().ErrorContext(r.Context(), "whatsapp: apply webhook", "error", err)
		http.Error(w, "retry later", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// Apply runs Sink for every event not applied before and returns how many
// were applied. It stops at the first failure, releasing that event's key.
func (rc *Receiver) Apply(ctx context.Context, events []Event) (int, error) {
	n := 0
	for _, e := range events {
		key := commerce.IdempotencyKey(e.Key())
		first, err := rc.Processed.Claim(ctx, key)
		if err != nil {
			return n, err
		}
		if !first {
			continue
		}
		if err := rc.Sink(ctx, e); err != nil {
			if rerr := rc.Processed.Release(ctx, key); rerr != nil {
				err = errors.Join(err, rerr)
			}
			return n, err
		}
		n++
	}
	return n, nil
}

func (rc *Receiver) log() *slog.Logger {
	if rc.Logger != nil {
		return rc.Logger
	}
	return slog.Default()
}
