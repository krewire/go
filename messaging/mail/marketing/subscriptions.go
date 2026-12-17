package marketing

import (
	"context"
	"errors"
	"slices"
	"time"
)

// DefaultConfirmTTL bounds how long a double opt-in link stays valid.
const DefaultConfirmTTL = 7 * 24 * time.Hour

// Subscriptions runs the subscriber lifecycle: double opt-in, one-click
// unsubscribe and bounce/complaint suppression.
type Subscriptions struct {
	Store  Store
	Signer *Signer
	Clock  Clock
	// Outcomes, when set, attributes unsubscribes, bounces and complaints
	// to the campaign that caused them for send reports.
	Outcomes OutcomeRecorder
	// ConfirmTTL defaults to DefaultConfirmTTL.
	ConfirmTTL time.Duration
}

// OutcomeRecorder attributes a post-send outcome to a campaign message.
type OutcomeRecorder interface {
	RecordOutcome(ctx context.Context, account, campaignID, email string, o Outcome) error
}

func (s *Subscriptions) now() time.Time { return clockOr(s.Clock).Now() }

// Subscribe records consent and puts the address in pending state for the
// list. The returned token goes into the confirmation mail; the address is
// not sendable until Confirm. Bounced or complained addresses are refused.
func (s *Subscriptions) Subscribe(ctx context.Context, account, listID, email, name string, consent Consent) (string, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return "", err
	}
	if account == "" || listID == "" || consent.Source == "" {
		return "", ErrInvalidInput
	}
	if _, err := s.Store.List(ctx, account, listID); err != nil {
		return "", err
	}
	now := s.now()
	if consent.At.IsZero() {
		consent.At = now
	}
	consent.ConfirmedAt = time.Time{}
	sub, err := s.Store.Subscriber(ctx, account, email)
	switch {
	case errors.Is(err, ErrNotFound):
		sub = Subscriber{Account: account, Email: email, Status: StatusPending}
	case err != nil:
		return "", err
	case sub.Status.Suppressed():
		return "", ErrSuppressed
	}
	if sub.Status != StatusSubscribed {
		sub.Status = StatusPending
		sub.Consent = consent
	}
	if name != "" {
		sub.Name = name
	}
	if !sub.InList(listID) {
		sub.Lists = append(sub.Lists, listID)
	}
	sub.UpdatedAt = now
	if err := s.Store.PutSubscriber(ctx, sub); err != nil {
		return "", err
	}
	ttl := s.ConfirmTTL
	if ttl <= 0 {
		ttl = DefaultConfirmTTL
	}
	return s.Signer.Sign(Claims{Purpose: PurposeConfirm, Account: account, Email: email}, now, ttl), nil
}

// Confirm completes double opt-in.
func (s *Subscriptions) Confirm(ctx context.Context, token string) (Subscriber, error) {
	now := s.now()
	c, err := s.Signer.Verify(token, PurposeConfirm, now)
	if err != nil {
		return Subscriber{}, err
	}
	sub, err := s.Store.Subscriber(ctx, c.Account, c.Email)
	if err != nil {
		return Subscriber{}, err
	}
	if sub.Status != StatusPending {
		return sub, nil
	}
	sub.Status, sub.Consent.ConfirmedAt, sub.UpdatedAt = StatusSubscribed, now, now
	return sub, s.Store.PutSubscriber(ctx, sub)
}

// UnsubscribeToken returns the never-expiring one-click unsubscribe token for
// an address; campaignID is attribution only.
func (s *Subscriptions) UnsubscribeToken(account, email, campaignID string) string {
	return s.Signer.Sign(Claims{Purpose: PurposeUnsubscribe, Account: account, Email: email, Campaign: campaignID}, s.now(), 0)
}

// Unsubscribe applies a one-click token. It needs no login, is idempotent,
// and stops every campaign of the account. Suppressed statuses are kept.
func (s *Subscriptions) Unsubscribe(ctx context.Context, token string) error {
	c, err := s.Signer.Verify(token, PurposeUnsubscribe, s.now())
	if err != nil {
		return err
	}
	return s.setStatus(ctx, c.Account, c.Email, c.Campaign, StatusUnsubscribed)
}

// HandleBounce is the hook for a hard bounce from a provider webhook or DSN.
func (s *Subscriptions) HandleBounce(ctx context.Context, account, email, campaignID string) error {
	return s.setStatus(ctx, account, email, campaignID, StatusBounced)
}

// HandleComplaint is the hook for a spam complaint (feedback loop).
func (s *Subscriptions) HandleComplaint(ctx context.Context, account, email, campaignID string) error {
	return s.setStatus(ctx, account, email, campaignID, StatusComplained)
}

func (s *Subscriptions) setStatus(ctx context.Context, account, email, campaignID string, st Status) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	sub, err := s.Store.Subscriber(ctx, account, email)
	if err != nil {
		return err
	}
	changed := sub.Status != st && !(st == StatusUnsubscribed && sub.Status.Suppressed())
	if changed {
		sub.Status, sub.UpdatedAt = st, s.now()
		if err := s.Store.PutSubscriber(ctx, sub); err != nil {
			return err
		}
	}
	if changed && campaignID != "" && s.Outcomes != nil {
		o := map[Status]Outcome{StatusUnsubscribed: OutcomeUnsubscribed, StatusBounced: OutcomeBounced, StatusComplained: OutcomeComplained}[st]
		// Attribution is best effort: an unknown campaign never blocks
		// the status change, which is already stored.
		if err := s.Outcomes.RecordOutcome(ctx, account, campaignID, email, o); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// RemoveFromList drops list membership without touching status.
func (s *Subscriptions) RemoveFromList(ctx context.Context, account, listID, email string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	sub, err := s.Store.Subscriber(ctx, account, email)
	if err != nil {
		return err
	}
	sub.Lists = slices.DeleteFunc(sub.Lists, func(l string) bool { return l == listID })
	sub.UpdatedAt = s.now()
	return s.Store.PutSubscriber(ctx, sub)
}
