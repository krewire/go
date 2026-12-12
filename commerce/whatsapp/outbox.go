package whatsapp

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// ItemState is where an outbox item is in delivery.
type ItemState string

const (
	ItemQueued  ItemState = "queued"  // waiting for NotBefore (first try, retry or throttled)
	ItemSending ItemState = "sending" // claimed by a dispatcher
	ItemSent    ItemState = "sent"    // accepted by the provider; Delivery tracks the rest
	ItemFailed  ItemState = "failed"  // accepted, then reported failed by the provider
	ItemDead    ItemState = "dead"    // dead-lettered: retries exhausted or a permanent error
	ItemSkipped ItemState = "skipped" // recipient no longer sendable (opted out)
)

// Item is one outbound message in the outbox.
type Item struct {
	ID       string           `json:"id"`
	StoreID  string           `json:"store_id"`
	Sender   string           `json:"sender"` // business number ID; selects the Channel
	To       string           `json:"to"`     // E.164
	Text     string           `json:"text,omitempty"`
	Template *TemplateMessage `json:"template,omitempty"` // set for template sends
	// ConversationID and MessageID link an inbox reply; BroadcastID a
	// broadcast recipient (consent is re-checked before sending).
	ConversationID string        `json:"conversation_id,omitempty"`
	MessageID      string        `json:"message_id,omitempty"`
	BroadcastID    string        `json:"broadcast_id,omitempty"`
	Automated      bool          `json:"automated,omitempty"`
	State          ItemState     `json:"state"`
	Delivery       DeliveryState `json:"delivery,omitempty"`
	Attempts       int           `json:"attempts"`
	NotBefore      time.Time     `json:"not_before"`
	LastError      string        `json:"last_error,omitempty"`
	// Reason says why the item is dead, failed or skipped.
	Reason     string    `json:"reason,omitempty"`
	ProviderID string    `json:"provider_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Advance applies a delivery status and reports whether it moved the item
// forward; late or out-of-order statuses change nothing.
func (it *Item) Advance(e Event, now time.Time) bool {
	if e.Status.rank() <= it.Delivery.rank() {
		return false
	}
	it.Delivery, it.UpdatedAt = e.Status, now
	if e.Status == DeliveryFailed {
		it.State, it.Reason = ItemFailed, strings.TrimSpace(e.ErrorCode+" "+e.ErrorText)
	}
	return true
}

// ItemFilter narrows Outbox.List; empty fields match everything except
// StoreID, which is required.
type ItemFilter struct {
	StoreID     string
	BroadcastID string
	State       ItemState
}

// Outbox is the durable, worker-friendly queue of outbound messages. Claim
// must hand each due item to exactly one caller (queued -> sending); for
// SQL use SELECT … FOR UPDATE SKIP LOCKED.
type Outbox interface {
	Enqueue(ctx context.Context, items ...Item) error
	// Claim marks up to limit queued items with NotBefore <= now as sending
	// and returns them, earliest first.
	Claim(ctx context.Context, now time.Time, limit int) ([]Item, error)
	Update(ctx context.Context, it Item) error
	// Recover returns items in sending whose UpdatedAt is before
	// staleBefore to queued (the restart path after a stopped worker).
	Recover(ctx context.Context, staleBefore time.Time) (int, error)
	// ApplyStatus atomically advances the item sent as e.ID with
	// Item.Advance and reports whether it changed (ErrNotFound: no item).
	ApplyStatus(ctx context.Context, e Event, now time.Time) (Item, bool, error)
	List(ctx context.Context, f ItemFilter) ([]Item, error)
}

// MemoryOutbox is an in-process Outbox.
type MemoryOutbox struct {
	mu    sync.Mutex
	items map[string]Item
}

// NewMemoryOutbox returns an empty MemoryOutbox.
func NewMemoryOutbox() *MemoryOutbox { return &MemoryOutbox{items: map[string]Item{}} }

// Enqueue implements Outbox; an existing ID is left unchanged.
func (o *MemoryOutbox) Enqueue(_ context.Context, items ...Item) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, it := range items {
		if _, ok := o.items[it.ID]; !ok {
			o.items[it.ID] = it
		}
	}
	return nil
}

// Claim implements Outbox.
func (o *MemoryOutbox) Claim(_ context.Context, now time.Time, limit int) ([]Item, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var due []Item
	for _, it := range o.items {
		if it.State == ItemQueued && !it.NotBefore.After(now) {
			due = append(due, it)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if !due[i].NotBefore.Equal(due[j].NotBefore) {
			return due[i].NotBefore.Before(due[j].NotBefore)
		}
		return due[i].ID < due[j].ID
	})
	if limit > 0 && len(due) > limit {
		due = due[:limit]
	}
	for i := range due {
		due[i].State, due[i].UpdatedAt = ItemSending, now
		o.items[due[i].ID] = due[i]
	}
	return due, nil
}

// Update implements Outbox.
func (o *MemoryOutbox) Update(_ context.Context, it Item) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, ok := o.items[it.ID]; !ok {
		return ErrNotFound
	}
	o.items[it.ID] = it
	return nil
}

// Recover implements Outbox.
func (o *MemoryOutbox) Recover(_ context.Context, staleBefore time.Time) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for id, it := range o.items {
		if it.State == ItemSending && it.UpdatedAt.Before(staleBefore) {
			it.State = ItemQueued
			o.items[id] = it
			n++
		}
	}
	return n, nil
}

// ApplyStatus implements Outbox.
func (o *MemoryOutbox) ApplyStatus(_ context.Context, e Event, now time.Time) (Item, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for id, it := range o.items {
		if e.ID != "" && it.ProviderID == e.ID && it.Sender == e.Sender {
			changed := it.Advance(e, now)
			o.items[id] = it
			return it, changed, nil
		}
	}
	return Item{}, false, ErrNotFound
}

// List implements Outbox, ordered by creation then ID.
func (o *MemoryOutbox) List(_ context.Context, f ItemFilter) ([]Item, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []Item
	for _, it := range o.items {
		if it.StoreID == f.StoreID && (f.BroadcastID == "" || it.BroadcastID == f.BroadcastID) &&
			(f.State == "" || it.State == f.State) {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b Item) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

// DeliveryReport counts a broadcast's (or any item set's) outcomes.
type DeliveryReport struct {
	Total     int  `json:"total"`
	Queued    int  `json:"queued"`   // not yet attempted or in flight
	Retrying  int  `json:"retrying"` // queued after a failed attempt
	Sent      int  `json:"sent"`     // accepted, no delivery receipt yet
	Delivered int  `json:"delivered"`
	Read      int  `json:"read"`
	Failed    int  `json:"failed"` // provider-reported failures
	Dead      int  `json:"dead"`   // dead-lettered
	Skipped   int  `json:"skipped"`
	Done      bool `json:"done"` // nothing left to send
}

// Report summarises items.
func Report(items []Item) DeliveryReport {
	r := DeliveryReport{Total: len(items)}
	for _, it := range items {
		switch it.State {
		case ItemQueued, ItemSending:
			if it.Attempts > 0 {
				r.Retrying++
			} else {
				r.Queued++
			}
		case ItemSent:
			switch it.Delivery {
			case DeliveryRead, DeliveryPlayed:
				r.Read++
			case DeliveryDelivered:
				r.Delivered++
			default:
				r.Sent++
			}
		case ItemFailed:
			r.Failed++
		case ItemDead:
			r.Dead++
		case ItemSkipped:
			r.Skipped++
		}
	}
	r.Done = r.Queued+r.Retrying == 0
	return r
}
