package marketing_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/messaging/mail"
	"pkg.krewire.com/go/messaging/mail/marketing"
)

type fakeClock struct {
	mu     sync.Mutex
	t      time.Time
	sleeps []time.Duration
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}
func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sleeps = append(c.sleeps, d)
	c.t = c.t.Add(d)
	return nil
}

// stampDriver records the fake time of every send and can fail on demand.
type stampDriver struct {
	clock *fakeClock
	fail  bool
	mu    sync.Mutex
	at    []time.Time
	msgs  []*mail.Message
}

func (d *stampDriver) Name() string { return "stamp" }
func (d *stampDriver) Close() error { return nil }
func (d *stampDriver) Send(_ context.Context, m *mail.Message) error {
	if _, err := mail.BuildMIME(m); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fail {
		return errors.New("smtp 421 try again later")
	}
	d.at = append(d.at, d.clock.Now())
	d.msgs = append(d.msgs, m)
	return nil
}

type env struct {
	ctx    context.Context
	clock  *fakeClock
	store  *marketing.MemoryStore
	outbox *marketing.MemoryOutbox
	ent    *marketing.MemoryEntitlements
	subs   *marketing.Subscriptions
	camps  *marketing.Campaigns
	driver *stampDriver
	disp   *marketing.Dispatcher
}

const acct = "store-a"

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	clock := newFakeClock()
	signer, err := marketing.NewSigner([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	store := marketing.NewMemoryStore()
	outbox := marketing.NewMemoryOutbox()
	ent := marketing.NewMemoryEntitlements(map[string]marketing.PlanLimit{"basic": {Max: 400}, "pro": {Unlimited: true}})
	ent.SetPlan(acct, "basic")
	subs := &marketing.Subscriptions{Store: store, Signer: signer, Clock: clock, Outcomes: outbox}
	driver := &stampDriver{clock: clock}
	e := &env{ctx: ctx, clock: clock, store: store, outbox: outbox, ent: ent, subs: subs, driver: driver,
		camps: &marketing.Campaigns{Store: store, Entitlements: ent, Outbox: outbox, Clock: clock},
		disp: &marketing.Dispatcher{Store: store, Outbox: outbox, Driver: driver, Subscriptions: subs, Entitlements: ent,
			UnsubscribeEndpoint: "https://shop.example.com/mail/unsubscribe", UnsubscribeMailto: "unsub@example.com",
			Rates: map[string]marketing.Rate{"stamp": {Messages: 1000, Per: time.Second}}, Clock: clock,
			Retry: marketing.RetryPolicy{MaxAttempts: 3, Initial: time.Minute, Max: time.Hour}}}
	if err := store.PutList(ctx, marketing.List{ID: "news", Account: acct, Name: "Newsletter"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// subscribe runs double opt-in for an address and returns it subscribed.
func (e *env) subscribe(t *testing.T, email string) {
	t.Helper()
	tok, err := e.subs.Subscribe(e.ctx, acct, "news", email, "", marketing.Consent{Source: "checkout"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.subs.Confirm(e.ctx, tok); err != nil {
		t.Fatal(err)
	}
}

func (e *env) campaign() marketing.Campaign {
	return marketing.Campaign{Account: acct, ListID: "news", From: "shop@example.com", Subject: "Hello {{.name}}",
		HTMLBody: `<p>Hi {{.email}}</p><a href="{{.unsubscribe_url}}">unsubscribe</a>`, TextBody: "Hi {{.email}}",
		Author: marketing.Author{Kind: marketing.AuthorHuman, ID: "owner"}}
}

func (e *env) drain(t *testing.T) {
	t.Helper()
	for i := 0; i < 20; i++ {
		res, err := e.disp.RunOnce(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if res.Claimed == 0 {
			return
		}
	}
}
