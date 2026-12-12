package marketing

import (
	"context"
	"sort"
	"sync"
	"time"
)

// State is where an outbox item is in delivery.
type State string

const (
	StateQueued   State = "queued"   // waiting for NotBefore (first try or retry)
	StateSending  State = "sending"  // claimed by a dispatcher
	StateSent     State = "sent"     // accepted by the driver
	StateDead     State = "dead"     // retries exhausted (dead-lettered)
	StateSkipped  State = "skipped"  // recipient no longer sendable at send time
	StateCanceled State = "canceled" // campaign cancelled before sending
)

// Outcome is a post-send event attributed to a sent message.
type Outcome string

const (
	OutcomeBounced      Outcome = "bounced"
	OutcomeComplained   Outcome = "complained"
	OutcomeUnsubscribed Outcome = "unsubscribed"
)

// Item is one campaign message in the outbox.
type Item struct {
	ID         string    `json:"id"`
	Account    string    `json:"account"`
	CampaignID string    `json:"campaign_id"`
	Email      string    `json:"email"`
	State      State     `json:"state"`
	Attempts   int       `json:"attempts"`
	NotBefore  time.Time `json:"not_before"`
	LastError  string    `json:"last_error,omitempty"`
	SkipReason Status    `json:"skip_reason,omitempty"`
	Outcome    Outcome   `json:"outcome,omitempty"`
}

// Report is the machine-readable send report of one campaign.
type Report struct {
	CampaignID   string `json:"campaign_id"`
	Total        int    `json:"total"`
	Queued       int    `json:"queued"`
	Retrying     int    `json:"retrying"`
	Sent         int    `json:"sent"`
	Failed       int    `json:"failed"`
	Skipped      int    `json:"skipped"`
	Bounced      int    `json:"bounced"`
	Complained   int    `json:"complained"`
	Unsubscribed int    `json:"unsubscribed"`
	Done         bool   `json:"done"`
}

// Outbox is the durable, worker-friendly queue of campaign messages. Claim
// must hand each due item to exactly one caller (state queued -> sending).
type Outbox interface {
	Enqueue(ctx context.Context, items []Item) error
	// Claim marks up to limit queued items with NotBefore <= now as sending
	// and returns them, earliest first.
	Claim(ctx context.Context, now time.Time, limit int) ([]Item, error)
	Update(ctx context.Context, it Item) error
	RecordOutcome(ctx context.Context, account, campaignID, email string, o Outcome) error
	Report(ctx context.Context, account, campaignID string) (Report, error)
	// DeadLetters lists dead items of a campaign for inspection or replay.
	DeadLetters(ctx context.Context, account, campaignID string) ([]Item, error)
}

// MemoryOutbox is an in-process Outbox.
type MemoryOutbox struct {
	mu    sync.Mutex
	items map[string]*Item
	order []string
}

// NewMemoryOutbox returns an empty MemoryOutbox.
func NewMemoryOutbox() *MemoryOutbox { return &MemoryOutbox{items: map[string]*Item{}} }

func (m *MemoryOutbox) Enqueue(_ context.Context, items []Item) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range items {
		if it.ID == "" {
			return ErrInvalidInput
		}
		if _, ok := m.items[it.ID]; !ok {
			m.order = append(m.order, it.ID)
		}
		c := it
		m.items[it.ID] = &c
	}
	return nil
}

func (m *MemoryOutbox) Claim(_ context.Context, now time.Time, limit int) ([]Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var due []*Item
	for _, id := range m.order {
		if it := m.items[id]; it.State == StateQueued && !it.NotBefore.After(now) {
			due = append(due, it)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].NotBefore.Before(due[j].NotBefore) })
	if limit > 0 && len(due) > limit {
		due = due[:limit]
	}
	out := make([]Item, len(due))
	for i, it := range due {
		it.State = StateSending
		out[i] = *it
	}
	return out, nil
}

func (m *MemoryOutbox) Update(_ context.Context, it Item) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[it.ID]; !ok {
		return ErrNotFound
	}
	c := it
	m.items[it.ID] = &c
	return nil
}

func (m *MemoryOutbox) RecordOutcome(_ context.Context, account, campaignID, email string, o Outcome) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.Account == account && it.CampaignID == campaignID && it.Email == email && it.State == StateSent {
			it.Outcome = o
			return nil
		}
	}
	return ErrNotFound
}

func (m *MemoryOutbox) Report(_ context.Context, account, campaignID string) (Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := Report{CampaignID: campaignID}
	for _, it := range m.items {
		if it.Account != account || it.CampaignID != campaignID {
			continue
		}
		r.Total++
		switch it.State {
		case StateQueued, StateSending:
			if it.Attempts > 0 {
				r.Retrying++
			} else {
				r.Queued++
			}
		case StateSent:
			r.Sent++
		case StateDead:
			r.Failed++
		case StateSkipped, StateCanceled:
			r.Skipped++
			if it.SkipReason == StatusUnsubscribed {
				r.Unsubscribed++
			}
		}
		switch it.Outcome {
		case OutcomeBounced:
			r.Bounced++
		case OutcomeComplained:
			r.Complained++
		case OutcomeUnsubscribed:
			r.Unsubscribed++
		}
	}
	r.Done = r.Total > 0 && r.Queued == 0 && r.Retrying == 0
	return r, nil
}

func (m *MemoryOutbox) DeadLetters(_ context.Context, account, campaignID string) ([]Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Item
	for _, id := range m.order {
		if it := m.items[id]; it.Account == account && it.CampaignID == campaignID && it.State == StateDead {
			out = append(out, *it)
		}
	}
	return out, nil
}

var _ Outbox = (*MemoryOutbox)(nil)
var _ OutcomeRecorder = (*MemoryOutbox)(nil)
