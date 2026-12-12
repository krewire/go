package whatsapp

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Limit is at most Messages per Per. A zero Limit is unlimited.
type Limit struct {
	Messages int           `json:"messages"`
	Per      time.Duration `json:"per"`
}

// Throttle caps sends per sender and per (sender, recipient) pair in a
// sliding window. Providers block numbers that burst, so a sender cap is
// always worth setting below the provider's documented throughput. It
// counts in this process; run one dispatcher per sender or supply a shared
// Throttler when several workers send for the same number.
type Throttle struct {
	PerSender    Limit
	PerRecipient Limit

	mu   sync.Mutex
	hits map[string][]time.Time
}

// Throttler decides whether a send may happen now.
type Throttler interface {
	// Reserve counts a send and returns true, or counts nothing and returns
	// the earliest time to try again.
	Reserve(ctx context.Context, sender, recipient string, now time.Time) (bool, time.Time, error)
}

// DefaultSenderLimit applies when Dispatcher.Throttle is nil.
var DefaultSenderLimit = Limit{Messages: 60, Per: time.Minute}

// Reserve implements Throttler: it records a send of sender to recipient at now if both limits
// allow it. Otherwise it records nothing and returns the earliest time a
// send could be allowed.
func (t *Throttle) Reserve(_ context.Context, sender, recipient string, now time.Time) (bool, time.Time, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hits == nil {
		t.hits = map[string][]time.Time{}
	}
	keys := []struct {
		k string
		l Limit
	}{{"s:" + sender, t.PerSender}, {"r:" + sender + "\x00" + recipient, t.PerRecipient}}
	if len(t.hits) > 10000 { // forget idle pairs
		longest := max(t.PerSender.Per, t.PerRecipient.Per)
		for k, h := range t.hits {
			if len(h) == 0 || !h[len(h)-1].After(now.Add(-longest)) {
				delete(t.hits, k)
			}
		}
	}
	retry := now
	for _, kl := range keys {
		if kl.l.Messages <= 0 || kl.l.Per <= 0 {
			continue
		}
		h := t.prune(kl.k, now.Add(-kl.l.Per))
		if len(h) >= kl.l.Messages {
			if at := h[len(h)-kl.l.Messages].Add(kl.l.Per); at.After(retry) {
				retry = at
			}
		}
	}
	if retry.After(now) {
		return false, retry, nil
	}
	for _, kl := range keys {
		if kl.l.Messages > 0 && kl.l.Per > 0 {
			t.hits[kl.k] = append(t.hits[kl.k], now)
		}
	}
	return true, now, nil
}

func (t *Throttle) prune(k string, after time.Time) []time.Time {
	h := t.hits[k]
	i := 0
	for i < len(h) && !h[i].After(after) {
		i++
	}
	h = h[i:]
	t.hits[k] = h
	return h
}

// RetryPolicy bounds delivery attempts. Backoff doubles from Initial up to
// Max; after MaxAttempts failed attempts the item is dead-lettered.
type RetryPolicy struct {
	MaxAttempts int
	Initial     time.Duration
	Max         time.Duration
}

// DefaultRetry is used when Dispatcher.Retry is zero.
var DefaultRetry = RetryPolicy{MaxAttempts: 5, Initial: 30 * time.Second, Max: 30 * time.Minute}

func (p RetryPolicy) withDefaults() RetryPolicy {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = DefaultRetry.MaxAttempts
	}
	if p.Initial <= 0 {
		p.Initial = DefaultRetry.Initial
	}
	if p.Max <= 0 {
		p.Max = max(DefaultRetry.Max, p.Initial)
	}
	return p
}

func (p RetryPolicy) backoff(attempt int) time.Duration {
	d := p.Initial
	for i := 1; i < attempt && d < p.Max; i++ {
		d *= 2
	}
	return min(d, p.Max)
}

// BatchResult counts one RunOnce.
type BatchResult struct {
	Claimed   int `json:"claimed"`
	Sent      int `json:"sent"`
	Retried   int `json:"retried"`
	Dead      int `json:"dead"`
	Skipped   int `json:"skipped"`
	Throttled int `json:"throttled"`
}

// Dispatcher delivers due outbox items. A failing or disconnected provider
// moves an item back to queued with a backoff and the error recorded; after
// Retry.MaxAttempts, or on a permanent provider error, the item is dead
// with its Reason. Broadcast items re-check consent at send time, so a
// contact who opted out after the broadcast was queued is skipped.
type Dispatcher struct {
	Outbox Outbox
	// Channels selects the channel for an item's Sender.
	Channels func(sender string) (Channel, bool)
	Contacts ContactStore
	// Throttle caps the send rate; nil applies DefaultSenderLimit.
	Throttle Throttler
	Retry    RetryPolicy
	Batch    int // items per RunOnce; default 50
	// Lease is the restart path: each RunOnce first returns items left in
	// sending for longer than Lease (a crashed worker) to the queue, so a
	// message may be sent twice but is never lost. Keep it above Batch times
	// the send timeout. Zero uses DefaultLease; negative disables it.
	Lease time.Duration
	// OnUpdate observes every item state change (Inbox.Track).
	OnUpdate func(ctx context.Context, it Item) error
	Now      func() time.Time
	Logger   *slog.Logger

	once sync.Once
	def  Throttle
}

// DefaultLease is the default Dispatcher.Lease.
const DefaultLease = 15 * time.Minute

// ChannelSet indexes channels by Sender for Dispatcher.Channels.
func ChannelSet(chs ...Channel) func(string) (Channel, bool) {
	m := map[string]Channel{}
	for _, c := range chs {
		m[c.Sender()] = c
	}
	return func(s string) (Channel, bool) { c, ok := m[s]; return c, ok }
}

func (d *Dispatcher) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

// RunOnce claims and processes one batch. It is safe to run from several
// workers when the Outbox claims atomically.
func (d *Dispatcher) RunOnce(ctx context.Context) (BatchResult, error) {
	var res BatchResult
	batch := d.Batch
	if batch <= 0 {
		batch = 50
	}
	lease := d.Lease
	if lease == 0 {
		lease = DefaultLease
	}
	if lease > 0 {
		if _, err := d.Outbox.Recover(ctx, d.now().Add(-lease)); err != nil {
			return res, err
		}
	}
	items, err := d.Outbox.Claim(ctx, d.now(), batch)
	if err != nil {
		return res, err
	}
	res.Claimed = len(items)
	var errs []error
	save := context.WithoutCancel(ctx) // record outcomes even while stopping
	for _, it := range items {
		if ctx.Err() != nil { // stopping: hand the rest back untouched
			it.State = ItemQueued
			errs = append(errs, d.Outbox.Update(save, it))
			continue
		}
		st, throttled, err := d.deliver(ctx, &it)
		switch st {
		case ItemSent:
			res.Sent++
		case ItemDead:
			res.Dead++
		case ItemSkipped:
			res.Skipped++
		case ItemQueued:
			if throttled {
				res.Throttled++
			} else {
				res.Retried++
			}
		}
		if err == nil {
			err = d.Outbox.Update(save, it)
		}
		if err == nil && d.OnUpdate != nil {
			err = d.OnUpdate(save, it)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return res, errors.Join(errs...)
}

func (d *Dispatcher) deliver(ctx context.Context, it *Item) (ItemState, bool, error) {
	now := d.now()
	finish := func(st ItemState, reason string) (ItemState, bool, error) {
		it.State, it.Reason, it.UpdatedAt = st, reason, now
		return st, false, nil
	}
	if it.BroadcastID != "" {
		if d.Contacts == nil {
			return finish(ItemDead, "no contact store to check consent")
		}
		c, err := d.Contacts.GetContact(ctx, it.StoreID, it.To)
		if err != nil && !errors.Is(err, ErrNotFound) {
			it.LastError = err.Error()
			return d.requeue(it, now, now.Add(time.Minute)), false, nil
		}
		if c.Consent != ConsentOptedIn {
			return finish(ItemSkipped, "contact not opted in")
		}
	}
	ch, ok := d.Channels(it.Sender)
	if !ok {
		return finish(ItemDead, "no channel configured for sender "+it.Sender)
	}
	allowed, at, err := d.throttle().Reserve(ctx, it.Sender, it.To, now)
	if err != nil {
		it.LastError, at = err.Error(), now.Add(time.Minute)
	}
	if err != nil || !allowed {
		return d.requeue(it, now, at), true, nil
	}
	var r SendResult
	if it.Template != nil {
		tm := *it.Template
		tm.To = it.To
		r, err = ch.SendTemplate(ctx, tm)
	} else {
		r, err = ch.Send(ctx, Message{To: it.To, Text: it.Text})
	}
	it.Attempts++
	if err == nil {
		it.ProviderID, it.LastError, it.Delivery = r.ProviderID, "", DeliverySent
		return finish(ItemSent, "")
	}
	it.LastError = err.Error()
	var se *SendError
	if errors.As(err, &se) && se.OptedOut && d.Contacts != nil {
		if _, cerr := SetConsent(context.WithoutCancel(ctx), d.Contacts, it.StoreID, it.To, ConsentOptedOut, "provider", now); cerr != nil {
			d.log().ErrorContext(ctx, "whatsapp: record provider opt-out", "item", it.ID, "error", cerr)
		}
	}
	retry := d.Retry.withDefaults()
	if !IsRetryable(err) {
		d.log().WarnContext(ctx, "whatsapp: dead-letter (permanent)", "item", it.ID, "error", err)
		return finish(ItemDead, "permanent: "+err.Error())
	}
	if it.Attempts >= retry.MaxAttempts {
		d.log().WarnContext(ctx, "whatsapp: dead-letter (retries exhausted)", "item", it.ID, "attempts", it.Attempts, "error", err)
		return finish(ItemDead, "retries exhausted: "+err.Error())
	}
	return d.requeue(it, now, now.Add(retry.backoff(it.Attempts))), false, nil
}

func (d *Dispatcher) throttle() Throttler {
	if d.Throttle != nil {
		return d.Throttle
	}
	d.once.Do(func() { d.def.PerSender = DefaultSenderLimit })
	return &d.def
}

func (d *Dispatcher) requeue(it *Item, now, at time.Time) ItemState {
	it.State, it.NotBefore, it.UpdatedAt = ItemQueued, at, now
	return ItemQueued
}

func (d *Dispatcher) log() *slog.Logger {
	if d.Logger != nil {
		return d.Logger
	}
	return slog.Default()
}

// OutboxJob adapts a Dispatcher to the cloud/worker Job contract
// (Run(ctx) error) without importing cloud: enqueue it with a schedule such
// as "* * * * *" and each run drains one batch. All state lives in the
// Outbox: a stopped worker hands unsent items back and a crashed one is
// recovered after Dispatcher.Lease, so restarting it resumes delivery.
type OutboxJob struct{ D *Dispatcher }

// Run implements the worker Job contract.
func (j OutboxJob) Run(ctx context.Context) error {
	_, err := j.D.RunOnce(ctx)
	return err
}
