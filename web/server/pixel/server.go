package pixel

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Secret is a store secret such as a conversion API access token. It never
// serialises: JSON gets "", text and fmt get "[redacted]". Read it with
// Reveal only in server-side adapters. Keep secrets in a secret store, not
// in page data.
type Secret string

const redacted = "[redacted]"

// Reveal returns the secret value.
func (s Secret) Reveal() string { return string(s) }

// String implements fmt.Stringer.
func (Secret) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (Secret) GoString() string { return redacted }

// Format redacts every verb, %v, %s, %q and %x included.
func (Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }

// MarshalJSON writes an empty string.
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`""`), nil }

// MarshalText writes nothing.
func (Secret) MarshalText() ([]byte, error) { return nil, nil }

// ServerCredential is a platform's server-side conversion credential. It is
// store configuration only: never rendered and never in page JSON.
type ServerCredential struct {
	Platform Platform `json:"platform"`
	PixelID  string   `json:"pixelId"`
	Token    Secret   `json:"token" secret:"true"`
}

// ServerEvent is a conversion sent from the server. DedupeKey equals the
// browser event ID (Meta eventID, TikTok event_id, Google transaction_id),
// so platforms count the browser and server copy once.
type ServerEvent struct {
	Tenant    string    `json:"tenant"`
	Platform  Platform  `json:"platform"`
	PixelID   string    `json:"pixelId"`
	Event     Event     `json:"event"`
	DedupeKey string    `json:"dedupeKey"`
	Value     float64   `json:"value,omitempty"`
	Currency  string    `json:"currency,omitempty"`
	SourceURL string    `json:"sourceUrl,omitempty"`
	Time      time.Time `json:"time"`
}

// Conversions sends server-side conversions. Core defines only the
// interface; platform conversion API adapters live in hub.
type Conversions interface {
	Send(ctx context.Context, cred ServerCredential, e ServerEvent) error
}

// Order identifies a completed order on the success page.
type Order struct {
	ID       string  `json:"id"`
	Value    float64 `json:"value"`
	Currency string  `json:"currency"`
}

// DedupeKey is the event ID of the order's purchase on every platform.
func (o Order) DedupeKey() string { return "purchase-" + o.ID }

// Deduper remembers which one-time events were sent. First reports true
// only the first time it sees key.
type Deduper interface {
	First(ctx context.Context, key string) (bool, error)
}

// MemDeduper is an in-memory Deduper with a retention period, for single
// processes; use a shared store (Redis SETNX, a unique index) in clusters.
type MemDeduper struct {
	// TTL defaults to 30 days.
	TTL  time.Duration
	Now  func() time.Time
	mu   sync.Mutex
	seen map[string]time.Time
}

// First implements Deduper.
func (d *MemDeduper) First(_ context.Context, key string) (bool, error) {
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	ttl := d.TTL
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen == nil {
		d.seen = map[string]time.Time{}
	}
	t := now()
	for k, at := range d.seen {
		if t.Sub(at) > ttl {
			delete(d.seen, k)
		}
	}
	if _, ok := d.seen[key]; ok {
		return false, nil
	}
	d.seen[key] = t
	return true, nil
}
