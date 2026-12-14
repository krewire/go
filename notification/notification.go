// Package notification provides a multi-channel notification dispatcher
// supporting email, database/in-app, and webhook channels with testing fakes.
package notification

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/krewire/krewire/httpclient"
	"github.com/krewire/krewire/mail"
)

const (
	// ChannelMail is the built-in email channel name.
	ChannelMail = "mail"
	// ChannelDatabase is the built-in in-app/database channel name.
	ChannelDatabase = "database"
	// ChannelWebhook is the built-in HTTP webhook channel name.
	ChannelWebhook = "webhook"
)

// ErrUnknownChannel is returned when a notification requests an unregistered channel.
var ErrUnknownChannel = errors.New("notification: unknown channel")

// Recipient identifies the target of a notification.
type Recipient struct {
	ID         string
	Email      string
	WebhookURL string
	Routes     map[string]string
}

// Route returns the destination address for channel, falling back to built-in fields.
func (r Recipient) Route(channel string) string {
	if r.Routes != nil {
		if v, ok := r.Routes[channel]; ok && v != "" {
			return v
		}
	}
	switch channel {
	case ChannelMail:
		return r.Email
	case ChannelWebhook:
		return r.WebhookURL
	case ChannelDatabase:
		return r.ID
	default:
		return ""
	}
}

// Notification defines which channels should deliver a message.
type Notification interface {
	Via(ctx context.Context, r Recipient) []string
}

// MailNotification is implemented by notifications that can render an email.
type MailNotification interface {
	Notification
	ToMail(ctx context.Context, r Recipient) (*mail.Message, error)
}

// DatabaseMessage represents a persisted in-app notification record.
type DatabaseMessage struct {
	Type      string         `json:"type"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	Data      map[string]any `json:"data,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// DatabaseNotification is implemented by notifications that can be stored in-app.
type DatabaseNotification interface {
	Notification
	ToDatabase(ctx context.Context, r Recipient) (DatabaseMessage, error)
}

// WebhookMessage represents a JSON webhook payload.
type WebhookMessage struct {
	URL     string            `json:"-"`
	Headers map[string]string `json:"-"`
	Payload any               `json:"payload"`
}

// WebhookNotification is implemented by notifications that can be sent to a webhook.
type WebhookNotification interface {
	Notification
	ToWebhook(ctx context.Context, r Recipient) (WebhookMessage, error)
}

// Channel delivers a Notification to a Recipient.
type Channel interface {
	Name() string
	Send(ctx context.Context, r Recipient, n Notification) error
}

// SentRecord captures a dispatched notification for test assertions.
type SentRecord struct {
	Channel      string
	Recipient    Recipient
	Notification Notification
}

// FakeRecorder captures notifications without delivering them.
type FakeRecorder struct {
	mu      sync.RWMutex
	records []SentRecord
}

func (f *FakeRecorder) add(rec SentRecord) {
	f.mu.Lock()
	f.records = append(f.records, rec)
	f.mu.Unlock()
}

// Records returns a snapshot of all captured notification dispatches.
func (f *FakeRecorder) Records() []SentRecord {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]SentRecord, len(f.records))
	copy(out, f.records)
	return out
}

// Notifier routes notifications across registered channels.
type Notifier struct {
	mu       sync.RWMutex
	channels map[string]Channel
	fake     *FakeRecorder
}

// NewNotifier creates a Notifier with the given channels registered.
func NewNotifier(channels ...Channel) *Notifier {
	n := &Notifier{
		channels: make(map[string]Channel),
	}
	for _, ch := range channels {
		n.Register(ch)
	}
	return n
}

// Register adds or replaces a delivery channel.
func (n *Notifier) Register(ch Channel) {
	if ch == nil {
		return
	}
	n.mu.Lock()
	if n.channels == nil {
		n.channels = make(map[string]Channel)
	}
	n.channels[ch.Name()] = ch
	n.mu.Unlock()
}

// Fake enables test recording mode and suppresses real channel delivery.
func (n *Notifier) Fake() *FakeRecorder {
	rec := &FakeRecorder{}
	n.mu.Lock()
	n.fake = rec
	n.mu.Unlock()
	return rec
}

// Send dispatches notif to recipient across all channels returned by Via.
func (n *Notifier) Send(ctx context.Context, recipient Recipient, notif Notification) error {
	if notif == nil {
		return nil
	}
	channels := notif.Via(ctx, recipient)

	n.mu.RLock()
	fake := n.fake
	n.mu.RUnlock()

	var errs []error
	for _, chName := range channels {
		if fake != nil {
			fake.add(SentRecord{Channel: chName, Recipient: recipient, Notification: notif})
			continue
		}
		n.mu.RLock()
		ch, ok := n.channels[chName]
		n.mu.RUnlock()
		if !ok {
			errs = append(errs, fmt.Errorf("%w: %s", ErrUnknownChannel, chName))
			continue
		}
		if err := ch.Send(ctx, recipient, notif); err != nil {
			errs = append(errs, fmt.Errorf("notification %s: %w", chName, err))
		}
	}
	return errors.Join(errs...)
}

// SendMany dispatches notif to multiple recipients.
func (n *Notifier) SendMany(ctx context.Context, recipients []Recipient, notif Notification) error {
	var errs []error
	for _, r := range recipients {
		if err := n.Send(ctx, r, notif); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// MailChannel delivers notifications via krewire/mail.
type MailChannel struct {
	Mailer *mail.Mailer
}

// Name returns ChannelMail.
func (c *MailChannel) Name() string { return ChannelMail }

// Send renders ToMail and sends it through Mailer.
func (c *MailChannel) Send(ctx context.Context, r Recipient, n Notification) error {
	if c.Mailer == nil {
		return errors.New("notification: nil Mailer")
	}
	mn, ok := n.(MailNotification)
	if !ok {
		return errors.New("notification: notification does not implement MailNotification")
	}
	msg, err := mn.ToMail(ctx, r)
	if err != nil {
		return err
	}
	if len(msg.To) == 0 {
		if addr := r.Route(ChannelMail); addr != "" {
			msg.To = []string{addr}
		}
	}
	return c.Mailer.Send(ctx, msg)
}

// DatabaseChannel delivers in-app notifications to a persistence callback.
type DatabaseChannel struct {
	Save func(ctx context.Context, r Recipient, msg DatabaseMessage) error
}

// Name returns ChannelDatabase.
func (c *DatabaseChannel) Name() string { return ChannelDatabase }

// Send renders ToDatabase and invokes Save.
func (c *DatabaseChannel) Send(ctx context.Context, r Recipient, n Notification) error {
	if c.Save == nil {
		return errors.New("notification: nil DatabaseChannel.Save")
	}
	dn, ok := n.(DatabaseNotification)
	if !ok {
		return errors.New("notification: notification does not implement DatabaseNotification")
	}
	msg, err := dn.ToDatabase(ctx, r)
	if err != nil {
		return err
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	}
	return c.Save(ctx, r, msg)
}

// WebhookChannel delivers JSON webhook notifications via krewire/httpclient.
type WebhookChannel struct {
	Client *httpclient.Client
}

// Name returns ChannelWebhook.
func (c *WebhookChannel) Name() string { return ChannelWebhook }

// Send renders ToWebhook and POSTs the JSON payload.
func (c *WebhookChannel) Send(ctx context.Context, r Recipient, n Notification) error {
	if c.Client == nil {
		return errors.New("notification: nil WebhookChannel.Client")
	}
	wn, ok := n.(WebhookNotification)
	if !ok {
		return errors.New("notification: notification does not implement WebhookNotification")
	}
	msg, err := wn.ToWebhook(ctx, r)
	if err != nil {
		return err
	}
	target := msg.URL
	if target == "" {
		target = r.Route(ChannelWebhook)
	}
	if target == "" {
		return errors.New("notification: empty webhook URL")
	}
	req := c.Client.R().Method("POST", target).WithJSON(msg.Payload)
	for k, v := range msg.Headers {
		req.WithHeader(k, v)
	}
	resp, err := req.Send(ctx)
	if err != nil {
		return err
	}
	if resp.Failed() {
		return fmt.Errorf("notification: webhook returned status %d", resp.StatusCode)
	}
	return nil
}
