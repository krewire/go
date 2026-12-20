package marketing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"pkg.krewire.com/go/messaging/mail"
)

// Rate is a sending rate: at most Messages per Per.
type Rate struct {
	Messages int
	Per      time.Duration
}

func (r Rate) interval() time.Duration {
	if r.Messages <= 0 || r.Per <= 0 {
		return 0
	}
	return r.Per / time.Duration(r.Messages)
}

// DefaultRate is deliberately conservative: provider accounts get blocked
// after bursts, so raise it per driver only after checking the provider limit.
var DefaultRate = Rate{Messages: 1, Per: 2 * time.Second}

// RetryPolicy bounds delivery attempts. Backoff doubles from Initial up to
// Max; after MaxAttempts the item is dead-lettered and its quota released.
type RetryPolicy struct {
	MaxAttempts int
	Initial     time.Duration
	Max         time.Duration
}

// DefaultRetry is used when Dispatcher.Retry is zero.
var DefaultRetry = RetryPolicy{MaxAttempts: 5, Initial: time.Minute, Max: time.Hour}

func (p RetryPolicy) backoff(attempt int) time.Duration {
	d := p.Initial
	for i := 1; i < attempt && d < p.Max; i++ {
		d *= 2
	}
	return min(d, p.Max)
}

// Dispatcher delivers due outbox items through one mail.Driver. It re-checks
// the subscriber at send time, so an address that unsubscribed, bounced or
// complained after the campaign was queued is skipped, never sent to.
type Dispatcher struct {
	Store         Store
	Outbox        Outbox
	Driver        mail.Driver
	Subscriptions *Subscriptions
	Entitlements  Entitlements
	Renderer      Renderer
	// UnsubscribeEndpoint is the HTTPS URL served by UnsubscribeHandler.
	UnsubscribeEndpoint string
	UnsubscribeMailto   string
	// Rates throttles per driver name; DefaultRate applies otherwise.
	Rates     map[string]Rate
	Retry     RetryPolicy
	BatchSize int
	Clock     Clock
	Logger    *slog.Logger

	mu   sync.Mutex
	next time.Time
}

// BatchResult counts what one RunOnce did.
type BatchResult struct {
	Claimed int `json:"claimed"`
	Sent    int `json:"sent"`
	Retried int `json:"retried"`
	Dead    int `json:"dead"`
	Skipped int `json:"skipped"`
}

func (d *Dispatcher) clock() Clock { return clockOr(d.Clock) }

func (d *Dispatcher) rate() Rate {
	if r, ok := d.Rates[d.Driver.Name()]; ok {
		return r
	}
	return DefaultRate
}

// throttle waits until the next send slot of this driver.
func (d *Dispatcher) throttle(ctx context.Context) error {
	d.mu.Lock()
	now := d.clock().Now()
	at := d.next
	if at.Before(now) {
		at = now
	}
	d.next = at.Add(d.rate().interval())
	d.mu.Unlock()
	if wait := at.Sub(now); wait > 0 {
		return d.clock().Sleep(ctx, wait)
	}
	return nil
}

// RunOnce claims one batch of due items and delivers it. Per-message
// failures are retried through the outbox; only outbox or context errors are
// returned, so a worker retries the batch job itself only on infrastructure
// failure.
func (d *Dispatcher) RunOnce(ctx context.Context) (BatchResult, error) {
	var res BatchResult
	limit := d.BatchSize
	if limit <= 0 {
		limit = 100
	}
	items, err := d.Outbox.Claim(ctx, d.clock().Now(), limit)
	if err != nil {
		return res, err
	}
	res.Claimed = len(items)
	for i, it := range items {
		if err := ctx.Err(); err != nil {
			d.requeue(items[i:])
			return res, err
		}
		state, err := d.deliver(ctx, &it)
		if err != nil {
			d.requeue(items[i:])
			return res, err
		}
		switch state {
		case StateSent:
			res.Sent++
		case StateDead:
			res.Dead++
		case StateSkipped, StateCanceled:
			res.Skipped++
		default:
			res.Retried++
		}
	}
	return res, nil
}

// requeue hands claimed but unprocessed items back to the outbox.
func (d *Dispatcher) requeue(items []Item) {
	for _, it := range items {
		it.State = StateQueued
		_ = d.Outbox.Update(context.Background(), it)
	}
}

func (d *Dispatcher) finish(ctx context.Context, it *Item, st State) (State, error) {
	it.State = st
	if st == StateDead || st == StateSkipped || st == StateCanceled {
		if d.Entitlements != nil {
			if err := d.Entitlements.ReleaseEmails(ctx, it.Account, 1); err != nil {
				return st, err
			}
		}
	}
	return st, d.Outbox.Update(ctx, *it)
}

func (d *Dispatcher) deliver(ctx context.Context, it *Item) (State, error) {
	c, err := d.Store.Campaign(ctx, it.Account, it.CampaignID)
	if err != nil {
		return "", err
	}
	if c.Status == CampaignCancelled {
		return d.finish(ctx, it, StateCanceled)
	}
	sub, err := d.Store.Subscriber(ctx, it.Account, it.Email)
	if errors.Is(err, ErrNotFound) {
		it.SkipReason = StatusUnsubscribed
		return d.finish(ctx, it, StateSkipped)
	}
	if err != nil {
		return "", err
	}
	if !sub.Sendable() {
		it.SkipReason = sub.Status
		return d.finish(ctx, it, StateSkipped)
	}
	msg, err := d.build(c, sub)
	if err == nil {
		if err = d.throttle(ctx); err != nil {
			return "", err
		}
		err = d.Driver.Send(ctx, msg)
	}
	it.Attempts++
	if err == nil {
		it.LastError = ""
		return d.finish(ctx, it, StateSent)
	}
	it.LastError = err.Error()
	retry := d.Retry
	if retry.MaxAttempts <= 0 {
		retry = DefaultRetry
	}
	d.log().Warn("mail: campaign message failed", "campaign", it.CampaignID, "item", it.ID,
		"driver", d.Driver.Name(), "attempt", it.Attempts, "error", err)
	if it.Attempts >= retry.MaxAttempts {
		return d.finish(ctx, it, StateDead)
	}
	it.NotBefore = d.clock().Now().Add(retry.backoff(it.Attempts))
	return d.finish(ctx, it, StateQueued)
}

func (d *Dispatcher) log() *slog.Logger {
	if d.Logger != nil {
		return d.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// build renders one message and attaches the List-Unsubscribe headers.
func (d *Dispatcher) build(c Campaign, s Subscriber) (*mail.Message, error) {
	token := d.Subscriptions.UnsubscribeToken(s.Account, s.Email, c.ID)
	link, err := UnsubscribeURL(d.UnsubscribeEndpoint, token)
	if err != nil {
		return nil, fmt.Errorf("unsubscribe endpoint: %w", err)
	}
	headers, err := ListUnsubscribeHeaders(d.UnsubscribeEndpoint, token, d.UnsubscribeMailto)
	if err != nil {
		return nil, err
	}
	r := d.Renderer
	if r == nil {
		r = TemplateRenderer{}
	}
	subject, html, text, err := r.Render(c, MergeVars(s, link))
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	msg := mail.NewMessage().SetFrom(c.From).AddTo(s.Email).SetSubject(subject).SetHTML(html).SetText(text).SetReplyTo(c.ReplyTo)
	for k, v := range headers {
		msg.SetHeader(k, v)
	}
	return msg, msg.Validate()
}

// BatchJob adapts a Dispatcher to the cloud/worker Job interface
// (Run(ctx) error) without importing it: enqueue it with a cron schedule
// such as "* * * * *" and every run drains one batch.
type BatchJob struct{ D *Dispatcher }

// Run implements the worker Job contract.
func (j BatchJob) Run(ctx context.Context) error {
	_, err := j.D.RunOnce(ctx)
	return err
}
