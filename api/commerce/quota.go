package commerce

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// QuotaDecision is a Decision about a quota feature with its numbers.
// Remaining is unlimited when Limit is.
type QuotaDecision struct {
	Decision
	Limit       Limit     `json:"limit"`
	Used        int64     `json:"used"`
	Remaining   Limit     `json:"remaining"`
	WindowStart time.Time `json:"window_start,omitzero"`
	WindowEnd   time.Time `json:"window_end,omitzero"`
}

// Explain adds the usage numbers to Decision.Explain.
func (q QuotaDecision) Explain() string {
	s := fmt.Sprintf("%s: %d used of %s", q.Feature, q.Used, q.Limit)
	if !q.WindowStart.IsZero() {
		s += fmt.Sprintf(" from %s to %s", q.WindowStart.UTC().Format(time.RFC3339), q.WindowEnd.UTC().Format(time.RFC3339))
	}
	return s + "; " + q.Decision.Explain()
}

// key returns the usage counter key and window for a quota feature at now.
func (m Merchant) key(ft Feature, now time.Time) (QuotaKey, time.Time, time.Time) {
	k := QuotaKey{MerchantID: m.acct.MerchantID, Feature: ft.Key}
	if ft.Reset != ResetMonthly || m.acct.Subscription == nil {
		return k, time.Time{}, time.Time{}
	}
	ws, we := monthWindow(m.acct.Subscription.Start, now)
	k.Window = ws.UTC()
	return k, ws, we
}

// Usage evaluates a quota against a usage count the caller holds (for
// example the number of stores it has). Allowed means one more unit fits.
func (m Merchant) Usage(feature string, used int64) QuotaDecision {
	return m.usageAt(m.now(), feature, used, 1)
}

func (m Merchant) usageAt(now time.Time, feature string, used, n int64) QuotaDecision {
	d, p, st := m.base(now)
	d.Feature = feature
	q := QuotaDecision{Used: used}
	ft, ok := m.e.Catalog.Feature(feature)
	switch {
	case !ok || ft.Kind != FeatureQuota:
		d.Reason = ReasonUnknown
	case st != "":
		d.Reason = st
	default:
		_, q.WindowStart, q.WindowEnd = m.key(ft, now)
		q.Limit = p.Quotas[feature]
		switch {
		case q.Limit == (Limit{}):
			d.Reason = ReasonNotInPlan
		case !q.Limit.Allows(used, n):
			d.Reason = ReasonQuotaExceeded
		default:
			d.Allowed, d.Reason = true, ReasonPlan
		}
	}
	q.Remaining = q.Limit.Remaining(used)
	if !d.Allowed && d.Reason != ReasonUnknown {
		d.Suggestions = m.suggest(func(c Plan) []BillingPeriod {
			if q.Limit.Less(c.Quotas[feature]) && (st != "" || c.Rank >= p.Rank) {
				return c.Periods
			}
			return nil
		}, nil)
	}
	q.Decision = d
	return q
}

// Quota reads the usage counter of a quota feature for the current window.
func (m Merchant) Quota(ctx context.Context, feature string) (QuotaDecision, error) {
	now := m.now()
	ft, _ := m.e.Catalog.Feature(feature)
	k, _, _ := m.key(ft, now)
	used, err := m.e.Quotas.Used(ctx, k)
	if err != nil {
		return QuotaDecision{}, err
	}
	return m.usageAt(now, feature, used, 1), nil
}

// Reserve holds n units of a quota feature (for example emails of a
// campaign) after checking the entitlement. Commit or Release the
// reservation through the QuotaStore. A denial is an *EntitlementError
// matching ErrNotEntitled, and ErrQuotaExceeded when the units do not fit.
func (m Merchant) Reserve(ctx context.Context, feature string, n int64) (Reservation, QuotaDecision, error) {
	now := m.now()
	ft, _ := m.e.Catalog.Feature(feature)
	k, _, _ := m.key(ft, now)
	used, err := m.e.Quotas.Used(ctx, k)
	if err != nil {
		return Reservation{}, QuotaDecision{}, err
	}
	q := m.usageAt(now, feature, used, n)
	if !q.Allowed && q.Reason != ReasonQuotaExceeded {
		return Reservation{}, q, &EntitlementError{Decision: q.Decision, Quota: &q}
	}
	// The store decides atomically; the pre-check above only explains.
	r, err := m.e.Quotas.Reserve(ctx, k, n, q.Limit)
	if errors.Is(err, ErrQuotaExceeded) {
		if used, uerr := m.e.Quotas.Used(ctx, k); uerr == nil {
			q = m.usageAt(now, feature, used, n)
		}
		q.Allowed, q.Reason = false, ReasonQuotaExceeded
		return Reservation{}, q, &EntitlementError{Decision: q.Decision, Quota: &q}
	}
	if err != nil {
		return Reservation{}, q, err
	}
	q = m.usageAt(now, feature, used+n, 0)
	return r, q, nil
}
