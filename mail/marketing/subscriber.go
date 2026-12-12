package marketing

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
)

// Status is a subscriber's delivery status. Only StatusSubscribed is ever
// sent to.
type Status string

const (
	// StatusPending awaits double opt-in confirmation.
	StatusPending      Status = "pending"
	StatusSubscribed   Status = "subscribed"
	StatusUnsubscribed Status = "unsubscribed"
	StatusBounced      Status = "bounced"
	StatusComplained   Status = "complained"
)

// Suppressed reports whether the status blocks sending for good: the address
// bounced or complained and must not be re-added by a plain subscribe.
func (s Status) Suppressed() bool { return s == StatusBounced || s == StatusComplained }

// Consent records how and when an address agreed to receive mail.
type Consent struct {
	Source      string    `json:"source"`
	At          time.Time `json:"at"`
	IP          string    `json:"ip,omitempty"`
	UserAgent   string    `json:"user_agent,omitempty"`
	ConfirmedAt time.Time `json:"confirmed_at,omitzero"`
}

// Subscriber is one address in an account (store). Status applies to every
// list and campaign of the account: unsubscribing once stops them all.
type Subscriber struct {
	Account   string            `json:"account"`
	Email     string            `json:"email"`
	Name      string            `json:"name,omitempty"`
	Lists     []string          `json:"lists,omitempty"`
	Status    Status            `json:"status"`
	Consent   Consent           `json:"consent"`
	Attrs     map[string]string `json:"attrs,omitempty"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// Sendable reports whether a campaign may be sent to the subscriber.
func (s Subscriber) Sendable() bool { return s.Status == StatusSubscribed }

// InList reports list membership.
func (s Subscriber) InList(id string) bool {
	for _, l := range s.Lists {
		if l == id {
			return true
		}
	}
	return false
}

// List is a named audience within an account.
type List struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
}

var (
	ErrNotFound      = errors.New("marketing: not found")
	ErrInvalidEmail  = errors.New("marketing: invalid email address")
	ErrSuppressed    = errors.New("marketing: address is suppressed after a bounce or complaint")
	ErrInvalidToken  = errors.New("marketing: invalid or expired token")
	ErrInvalidInput  = errors.New("marketing: invalid input")
	ErrNotApproved   = errors.New("marketing: campaign was not approved")
	ErrNeedsApproval = errors.New("marketing: campaign needs human approval")
)

// NormalizeEmail validates a bare address and lowercases it, so the same
// mailbox always maps to one subscriber.
func NormalizeEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" {
		return "", ErrInvalidEmail
	}
	return strings.ToLower(a.Address), nil
}

// Store persists subscribers, lists and campaigns. Implementations must make
// each method atomic; the MemoryStore is the reference.
type Store interface {
	PutList(ctx context.Context, l List) error
	List(ctx context.Context, account, id string) (List, error)
	PutSubscriber(ctx context.Context, s Subscriber) error
	Subscriber(ctx context.Context, account, email string) (Subscriber, error)
	// Members returns every subscriber of the list, whatever the status.
	Members(ctx context.Context, account, listID string) ([]Subscriber, error)
	PutCampaign(ctx context.Context, c Campaign) error
	Campaign(ctx context.Context, account, id string) (Campaign, error)
}
