package commerce

import (
	"fmt"
	"slices"
	"time"
)

// SubscriptionStatus is the stored state of a subscription. It is only a
// label: entitlement checks always evaluate Start and End against the clock,
// so an "active" subscription past its End grants nothing.
type SubscriptionStatus string

const (
	// SubscriptionActive renews at End.
	SubscriptionActive SubscriptionStatus = "active"
	// SubscriptionCancelled does not renew but stays usable until End.
	SubscriptionCancelled SubscriptionStatus = "cancelled"
	// SubscriptionSuspended grants nothing, whatever End says (for example
	// after a charge-back).
	SubscriptionSuspended SubscriptionStatus = "suspended"
	// SubscriptionExpired records that the expiry was processed.
	SubscriptionExpired SubscriptionStatus = "expired"
)

// Subscription is a merchant's plan for one billing period: the half-open
// interval [Start, End). A trial has Trial set; its Period may be empty.
// OrderID links the payment that paid for the period (plan billing uses the
// same Provider and Settler path as store checkouts).
type Subscription struct {
	MerchantID string             `json:"merchant_id"`
	Plan       string             `json:"plan"`
	Period     BillingPeriod      `json:"period,omitempty"`
	Trial      bool               `json:"trial,omitempty"`
	Start      time.Time          `json:"start"`
	End        time.Time          `json:"end"`
	Status     SubscriptionStatus `json:"status"`
	OrderID    string             `json:"order_id,omitempty"`
}

// Validate checks the subscription against the catalog.
func (s Subscription) Validate(c *PlanCatalog) error {
	var f fieldErrs
	p, ok := c.Plan(s.Plan)
	switch {
	case !ok:
		f.add("plan", "unknown_plan", "unknown plan "+s.Plan)
	case s.Trial && s.Period == "":
	case !slices.Contains(p.Periods, s.Period):
		f.add("period", "invalid", fmt.Sprintf("plan %s is billed %v", s.Plan, p.Periods))
	}
	if s.Start.IsZero() || !s.End.After(s.Start) {
		f.add("end", "invalid", "end must be after start")
	}
	switch s.Status {
	case SubscriptionActive, SubscriptionCancelled, SubscriptionSuspended, SubscriptionExpired:
	default:
		f.add("status", "invalid", "must be active, cancelled, suspended or expired")
	}
	return f.err()
}

// state evaluates the subscription at now: "" when it grants its plan, or
// the denial reason.
func (s *Subscription) state(now time.Time) Reason {
	switch {
	case s == nil:
		return ReasonNoSubscription
	case s.Status == SubscriptionSuspended:
		return ReasonSuspended
	case now.Before(s.Start):
		return ReasonNotStarted
	case !now.Before(s.End):
		return ReasonExpired
	}
	return ""
}

// ActiveAt reports whether the subscription grants its plan at now.
func (s *Subscription) ActiveAt(now time.Time) bool { return s.state(now) == "" }

// NewTrial starts the catalog's trial at now. A trial cannot publish or go
// live (ErrTrialCannotPublish).
func (c *PlanCatalog) NewTrial(merchantID string, now time.Time) (Subscription, error) {
	if c.TrialDays <= 0 {
		var f fieldErrs
		f.add("trial", "not_configured", "the plan catalog has no trial")
		return Subscription{}, f.err()
	}
	return Subscription{MerchantID: merchantID, Plan: c.TrialPlan, Trial: true, Start: now,
		End: now.AddDate(0, 0, c.TrialDays), Status: SubscriptionActive}, nil
}

// PeriodEnd returns the end of a billing period starting at start. Months
// are clamped to the last day, so Jan 31 + monthly is Feb 28 (or 29).
func PeriodEnd(start time.Time, p BillingPeriod) time.Time {
	if p == PeriodAnnual {
		return addMonthsClamped(start, 12)
	}
	return addMonthsClamped(start, 1)
}

func addMonthsClamped(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(months), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d, last)-1)
}

// monthWindow returns the monthly usage window containing now, anchored on
// anchor's day of month.
func monthWindow(anchor, now time.Time) (time.Time, time.Time) {
	if now.Before(anchor) {
		return anchor, addMonthsClamped(anchor, 1)
	}
	ay, am, _ := anchor.Date()
	ny, nm, _ := now.In(anchor.Location()).Date()
	k := (ny-ay)*12 + int(nm-am)
	start := addMonthsClamped(anchor, k)
	if start.After(now) {
		k--
		start = addMonthsClamped(anchor, k)
	}
	return start, addMonthsClamped(anchor, k+1)
}

// PurchaseStatus is the payment state of an add-on purchase. Only paid
// purchases grant anything.
type PurchaseStatus string

const (
	PurchasePending  PurchaseStatus = "pending"
	PurchasePaid     PurchaseStatus = "paid"
	PurchaseRefunded PurchaseStatus = "refunded"
)

// Purchase is an add-on bought by a merchant. It is owned independently of
// the plan: it stays when the plan ends. A once purchase has no End; a
// per-period purchase grants [Start, End) and must have an End.
type Purchase struct {
	ID         string         `json:"id"`
	MerchantID string         `json:"merchant_id"`
	AddOn      string         `json:"add_on"`
	Status     PurchaseStatus `json:"status"`
	Start      time.Time      `json:"start"`
	End        time.Time      `json:"end,omitzero"`
	OrderID    string         `json:"order_id,omitempty"`
}

// activeAt reports whether a paid purchase grants its add-on at now. A
// per-period purchase without an End fails closed.
func (p Purchase) activeAt(a AddOn, now time.Time) bool {
	if p.Status != PurchasePaid || now.Before(p.Start) {
		return false
	}
	if a.Billing == AddOnPerPeriod && p.End.IsZero() {
		return false
	}
	return p.End.IsZero() || now.Before(p.End)
}
