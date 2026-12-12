package commerce

import (
	"context"
	"slices"
	"time"
)

// SubscriptionEventType names a subscription lifecycle event.
type SubscriptionEventType string

const (
	SubscriptionStarted    SubscriptionEventType = "started"
	SubscriptionRenewed    SubscriptionEventType = "renewed"
	SubscriptionUpgraded   SubscriptionEventType = "upgraded"
	SubscriptionDowngraded SubscriptionEventType = "downgraded"
	SubscriptionEnded      SubscriptionEventType = "expired"
)

// QuotaChange is a quota limit that a change lowers.
type QuotaChange struct {
	Feature string `json:"feature"`
	From    Limit  `json:"from"`
	To      Limit  `json:"to"`
}

// PlanImpact lists what a change takes away: flags, add-ons granted by plan
// rules (purchased add-ons are never lost) and lowered quotas.
type PlanImpact struct {
	LostFlags     []string      `json:"lost_flags,omitempty"`
	LostAddOns    []string      `json:"lost_add_ons,omitempty"`
	ReducedQuotas []QuotaChange `json:"reduced_quotas,omitempty"`
}

// Empty reports whether nothing is lost.
func (p PlanImpact) Empty() bool {
	return len(p.LostFlags) == 0 && len(p.LostAddOns) == 0 && len(p.ReducedQuotas) == 0
}

// SubscriptionEvent is one lifecycle event. Impact is set for downgrades and
// expiry.
type SubscriptionEvent struct {
	Type       SubscriptionEventType `json:"type"`
	MerchantID string                `json:"merchant_id"`
	At         time.Time             `json:"at"`
	From       *Subscription         `json:"from,omitempty"`
	To         *Subscription         `json:"to,omitempty"`
	Impact     PlanImpact            `json:"impact,omitzero"`
}

// DowngradePolicy decides whether a downgrade may happen, for example by
// refusing while the merchant runs more stores than the new plan allows. A
// non-nil error refuses the change.
type DowngradePolicy interface {
	Downgrade(ctx context.Context, ev SubscriptionEvent) error
}

// SubscriptionLifecycle classifies subscription changes, applies the
// downgrade policy and calls hooks. It stores nothing: persist the new
// subscription when Change returns no error. Hooks run after the policy
// accepts and should be idempotent.
type SubscriptionLifecycle struct {
	Catalog *PlanCatalog
	Policy  DowngradePolicy
	Hooks   []func(context.Context, SubscriptionEvent)
	Now     func() time.Time
}

func (l SubscriptionLifecycle) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Change moves a merchant from one subscription (nil for none) to the next.
// Same plan and period is a renewal; converting a trial or starting from
// none is a start; otherwise the plan rank, then the period (annual above
// monthly), decides upgrade or downgrade, and at equal rank a change that
// loses something is a downgrade.
func (l SubscriptionLifecycle) Change(ctx context.Context, from *Subscription, to Subscription) (SubscriptionEvent, error) {
	if err := to.Validate(l.Catalog); err != nil {
		return SubscriptionEvent{}, err
	}
	ev := SubscriptionEvent{MerchantID: to.MerchantID, At: l.now(), From: from, To: &to}
	switch {
	case from == nil || (from.Trial && !to.Trial):
		ev.Type = SubscriptionStarted
	case from.Plan == to.Plan && from.Period == to.Period && from.Trial == to.Trial:
		ev.Type = SubscriptionRenewed
	default:
		fp, _ := l.Catalog.Plan(from.Plan)
		tp, _ := l.Catalog.Plan(to.Plan)
		ev.Impact = l.impact(fp, from.Period, from.Trial, &tp, to.Period, to.Trial)
		cmp := tp.Rank - fp.Rank
		if cmp == 0 {
			cmp = to.Period.rank() - from.Period.rank()
		}
		if cmp < 0 || (cmp == 0 && !ev.Impact.Empty()) {
			ev.Type = SubscriptionDowngraded
		} else {
			ev.Type = SubscriptionUpgraded
		}
	}
	if ev.Type == SubscriptionDowngraded && l.Policy != nil {
		if err := l.Policy.Downgrade(ctx, ev); err != nil {
			return ev, err
		}
	}
	l.emit(ctx, ev)
	return ev, nil
}

// Expire reports and emits an expiry when s has ended at now (or is
// suspended). Whatever its stored status, an ended subscription grants
// nothing; Impact lists what the merchant lost (purchased add-ons stay).
func (l SubscriptionLifecycle) Expire(ctx context.Context, s Subscription) (SubscriptionEvent, bool) {
	now := l.now()
	if s.Status == SubscriptionExpired || s.state(now) == "" || s.state(now) == ReasonNotStarted {
		return SubscriptionEvent{}, false
	}
	p, _ := l.Catalog.Plan(s.Plan)
	ev := SubscriptionEvent{Type: SubscriptionEnded, MerchantID: s.MerchantID, At: now, From: &s,
		Impact: l.impact(p, s.Period, s.Trial, nil, "", false)}
	l.emit(ctx, ev)
	return ev, true
}

func (l SubscriptionLifecycle) emit(ctx context.Context, ev SubscriptionEvent) {
	for _, h := range l.Hooks {
		h(ctx, ev)
	}
}

// impact compares what from grants with what to grants (nil: nothing).
func (l SubscriptionLifecycle) impact(from Plan, fper BillingPeriod, ftrial bool, to *Plan, tper BillingPeriod, ttrial bool) PlanImpact {
	var out PlanImpact
	var tp Plan
	if to != nil {
		tp = *to
	}
	for _, f := range from.Flags {
		if !slices.Contains(tp.Flags, f) {
			out.LostFlags = append(out.LostFlags, f)
		}
	}
	granted := func(p Plan, per BillingPeriod, trial bool, addOn string) bool {
		return slices.ContainsFunc(p.Includes, func(g AddOnGrant) bool { return g.AddOn == addOn && g.grants(per, trial) })
	}
	for _, g := range from.Includes {
		if g.grants(fper, ftrial) && !granted(tp, tper, ttrial, g.AddOn) && !slices.Contains(out.LostAddOns, g.AddOn) {
			out.LostAddOns = append(out.LostAddOns, g.AddOn)
		}
	}
	for _, ft := range l.Catalog.Features {
		if lim, ok := from.Quotas[ft.Key]; ok && tp.Quotas[ft.Key].Less(lim) {
			out.ReducedQuotas = append(out.ReducedQuotas, QuotaChange{Feature: ft.Key, From: lim, To: tp.Quotas[ft.Key]})
		}
	}
	return out
}
