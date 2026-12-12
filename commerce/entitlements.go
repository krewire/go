package commerce

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Reason explains an entitlement decision.
type Reason string

const (
	ReasonPlan           Reason = "granted_by_plan"
	ReasonPlanRule       Reason = "granted_by_plan_rule"
	ReasonPurchase       Reason = "granted_by_purchase"
	ReasonExpired        Reason = "expired"
	ReasonNoSubscription Reason = "no_subscription"
	ReasonNotStarted     Reason = "not_started"
	ReasonSuspended      Reason = "suspended"
	ReasonNotInPlan      Reason = "not_in_plan"
	ReasonNotPurchased   Reason = "not_purchased"
	ReasonTrial          Reason = "trial"
	ReasonQuotaExceeded  Reason = "quota_exceeded"
	ReasonUnknown        Reason = "unknown"
)

// Suggestion is an upgrade or add-on that would grant what was denied.
type Suggestion struct {
	Kind    string          `json:"kind"` // "plan" or "add_on"
	Code    string          `json:"code"`
	Periods []BillingPeriod `json:"periods,omitempty"`
}

// Decision is the answer to one entitlement question, with everything a
// support agent needs to explain it: feature or add-on, plan, period, rule,
// purchase, expiry and what would grant it.
type Decision struct {
	Allowed     bool          `json:"allowed"`
	Reason      Reason        `json:"reason"`
	Feature     string        `json:"feature,omitempty"`
	AddOn       string        `json:"add_on,omitempty"`
	Plan        string        `json:"plan,omitempty"`
	Period      BillingPeriod `json:"period,omitempty"`
	Trial       bool          `json:"trial,omitempty"`
	Rule        string        `json:"rule,omitempty"`
	PurchaseID  string        `json:"purchase_id,omitempty"`
	ExpiresAt   time.Time     `json:"expires_at,omitzero"`
	ExpiredAt   time.Time     `json:"expired_at,omitzero"`
	At          time.Time     `json:"at"`
	Suggestions []Suggestion  `json:"suggestions,omitempty"`
}

// Explain renders the decision as one sentence for a person.
func (d Decision) Explain() string {
	subject := d.Feature
	if d.Feature == "" || (d.AddOn != "" && d.Reason != ReasonPlan) {
		subject = "add-on " + d.AddOn
		if d.Feature != "" {
			subject = d.Feature + " (via add-on " + d.AddOn + ")"
		}
	}
	verdict := "denied"
	if d.Allowed {
		verdict = "allowed"
	}
	plan := "plan " + d.Plan
	if d.Period != "" {
		plan += " (" + string(d.Period) + ")"
	}
	if d.Trial {
		plan += " (trial)"
	}
	var why string
	switch d.Reason {
	case ReasonPlan:
		why = "included in " + plan
	case ReasonPlanRule:
		why = d.Rule
	case ReasonPurchase:
		why = "purchase " + d.PurchaseID
	case ReasonExpired:
		why = "expired on " + d.ExpiredAt.UTC().Format(time.RFC3339)
		if d.PurchaseID != "" {
			why = "purchase " + d.PurchaseID + " " + why
		} else if d.Plan != "" {
			why = plan + " " + why
		}
	case ReasonNoSubscription:
		why = "no subscription"
	case ReasonNotStarted:
		why = plan + " has not started yet"
	case ReasonSuspended:
		why = plan + " is suspended"
	case ReasonNotInPlan:
		why = "not included in " + plan
	case ReasonNotPurchased:
		why = "not purchased"
	case ReasonTrial:
		why = plan + " is a trial; a trial cannot publish or go live or use paid plan rules"
	case ReasonQuotaExceeded:
		why = "quota exceeded on " + plan
	default:
		why = "unknown feature or add-on"
	}
	s := subject + " is " + verdict + ": " + why
	if d.Allowed {
		if d.ExpiresAt.IsZero() {
			s += ", with no end date"
		} else {
			s += ", until " + d.ExpiresAt.UTC().Format(time.RFC3339)
		}
	}
	if len(d.Suggestions) > 0 {
		var opts []string
		for _, sg := range d.Suggestions {
			if sg.Kind == "plan" {
				opts = append(opts, fmt.Sprintf("subscribe to plan %s %v", sg.Code, sg.Periods))
			} else {
				opts = append(opts, "buy add-on "+sg.Code)
			}
		}
		s += ". Options: " + strings.Join(opts, "; ")
	}
	return s + "."
}

// ErrNotEntitled classifies every denied entitlement; match it with
// errors.Is. The concrete *EntitlementError carries the Decision.
var ErrNotEntitled = errors.New("commerce: not entitled")

// ErrTrialCannotPublish is returned when a store on a trial tries to publish
// or go live. It also matches ErrNotEntitled.
var ErrTrialCannotPublish = errors.New("commerce: a trial cannot publish or go live")

// EntitlementError is a denied Decision as an error. Map it to HTTP 403.
type EntitlementError struct {
	Decision Decision
	Quota    *QuotaDecision
}

func (e *EntitlementError) Error() string {
	if e.Quota != nil {
		return "commerce: " + e.Quota.Explain()
	}
	return "commerce: " + e.Decision.Explain()
}

// Is matches ErrNotEntitled, and ErrTrialCannotPublish or ErrQuotaExceeded
// by reason.
func (e *EntitlementError) Is(target error) bool {
	switch target {
	case ErrNotEntitled:
		return true
	case ErrTrialCannotPublish:
		return e.Decision.Reason == ReasonTrial
	case ErrQuotaExceeded:
		return e.Decision.Reason == ReasonQuotaExceeded
	}
	return false
}

// MerchantAccount is the state an entitlement check reads: the current
// subscription (nil when none) and every add-on purchase.
type MerchantAccount struct {
	MerchantID   string        `json:"merchant_id"`
	Subscription *Subscription `json:"subscription,omitempty"`
	Purchases    []Purchase    `json:"purchases,omitempty"`
}

// Entitlements answers feature, quota and add-on questions on the server.
// Catalog is required; Quotas is needed for Quota and Reserve; Now defaults
// to time.Now and is injectable for tests.
type Entitlements struct {
	Catalog *PlanCatalog
	Quotas  QuotaStore
	Now     func() time.Time
}

// For binds a merchant's account.
func (e *Entitlements) For(acct MerchantAccount) Merchant { return Merchant{e: e, acct: acct} }

// Merchant is Entitlements bound to one account.
type Merchant struct {
	e    *Entitlements
	acct MerchantAccount
}

func (m Merchant) now() time.Time {
	if m.e.Now != nil {
		return m.e.Now()
	}
	return time.Now()
}

// base fills the plan facts of a decision and returns the plan state.
func (m Merchant) base(now time.Time) (Decision, Plan, Reason) {
	d := Decision{At: now}
	s := m.acct.Subscription
	if s == nil {
		return d, Plan{}, ReasonNoSubscription
	}
	d.Plan, d.Period, d.Trial = s.Plan, s.Period, s.Trial
	p, ok := m.e.Catalog.Plan(s.Plan)
	st := s.state(now)
	if !ok && st == "" {
		st = ReasonUnknown
	}
	switch st {
	case "":
		d.ExpiresAt = s.End
	case ReasonExpired:
		d.ExpiredAt = s.End
	}
	return d, p, st
}

// Can reports whether the merchant may use a feature now: from the active
// plan, or from an add-on (purchased or granted by a plan rule) that
// unlocks it. For a quota feature it reports whether the plan's limit is
// above zero; use Quota for usage.
func (m Merchant) Can(feature string) Decision {
	now := m.now()
	d, p, st := m.base(now)
	d.Feature = feature
	ft, ok := m.e.Catalog.Feature(feature)
	if !ok {
		d.Reason = ReasonUnknown
		return d
	}
	if st == "" && (slices.Contains(p.Flags, feature) || (ft.Kind == FeatureQuota && p.Quotas[feature] != Limit{})) {
		d.Allowed, d.Reason = true, ReasonPlan
		return d
	}
	for _, a := range m.e.Catalog.AddOns {
		if slices.Contains(a.Flags, feature) {
			if ad := m.Check(a.Code); ad.Allowed {
				ad.Feature = feature
				return ad
			}
		}
	}
	d.Reason = st
	if st == "" {
		d.Reason = ReasonNotInPlan
	}
	d.Suggestions = m.suggest(func(p Plan) []BillingPeriod {
		if slices.Contains(p.Flags, feature) || p.Quotas[feature] != (Limit{}) {
			return p.Periods
		}
		return nil
	}, func(a AddOn) bool { return slices.Contains(a.Flags, feature) })
	return d
}

// Check reports whether the merchant holds an add-on now. A paid purchase
// grants it independently of the plan; a plan rule grants it only while the
// plan is active, for the rule's periods, and not during a trial unless the
// rule says so.
func (m Merchant) Check(addOn string) Decision {
	now := m.now()
	d, p, st := m.base(now)
	d.AddOn = addOn
	a, ok := m.e.Catalog.AddOn(addOn)
	if !ok {
		d.Reason = ReasonUnknown
		return d
	}
	var lapsed *Purchase
	for i, pu := range m.acct.Purchases {
		if pu.AddOn != addOn {
			continue
		}
		if pu.activeAt(a, now) {
			d.Allowed, d.Reason, d.PurchaseID, d.ExpiresAt, d.ExpiredAt = true, ReasonPurchase, pu.ID, pu.End, time.Time{}
			return d
		}
		if pu.Status == PurchasePaid && !pu.End.IsZero() && !now.Before(pu.End) &&
			(lapsed == nil || pu.End.After(lapsed.End)) {
			lapsed = &m.acct.Purchases[i]
		}
	}
	var rule *AddOnGrant
	for i, g := range p.Includes {
		if g.AddOn == addOn && g.grants(d.Period, false) {
			rule = &p.Includes[i]
			break
		}
	}
	if rule != nil {
		d.Rule = rule.describe(p.Code)
	}
	switch {
	case rule != nil && st == "" && rule.grants(d.Period, d.Trial):
		d.Allowed, d.Reason = true, ReasonPlanRule
		return d
	case rule != nil && st == ReasonExpired && (lapsed == nil || d.ExpiredAt.After(lapsed.End)):
		d.Reason = ReasonExpired
	case lapsed != nil:
		d.Reason, d.PurchaseID, d.ExpiredAt = ReasonExpired, lapsed.ID, lapsed.End
	case rule != nil && st == "" && d.Trial:
		d.Reason = ReasonTrial
	case rule != nil && st != "":
		d.Reason = st
	default:
		d.Reason = ReasonNotPurchased
	}
	d.ExpiresAt = time.Time{}
	d.Suggestions = m.suggest(func(p Plan) []BillingPeriod {
		var out []BillingPeriod
		for _, g := range p.Includes {
			if g.AddOn == addOn {
				for _, per := range p.Periods {
					if g.grants(per, false) && !slices.Contains(out, per) {
						out = append(out, per)
					}
				}
			}
		}
		return out
	}, func(x AddOn) bool { return x.Code == addOn })
	return d
}

// CanPublish reports whether the merchant's store may publish or go live.
// The rule: only an active, paid (non-trial) subscription may publish. A
// trial gets ErrTrialCannotPublish; anything else denied gets
// ErrNotEntitled. Both are *EntitlementError with the Decision.
func (m Merchant) CanPublish() (Decision, error) {
	d, _, st := m.base(m.now())
	d.Feature = "publish"
	switch {
	case st != "":
		d.Reason = st
	case d.Trial:
		d.Reason = ReasonTrial
	default:
		d.Allowed, d.Reason = true, ReasonPlan
		return d, nil
	}
	d.Suggestions = m.suggest(func(p Plan) []BillingPeriod { return p.Periods }, nil)
	return d, &EntitlementError{Decision: d}
}

// suggest lists non-trial plans (by rank) and add-ons that would grant.
func (m Merchant) suggest(plan func(Plan) []BillingPeriod, addOn func(AddOn) bool) []Suggestion {
	var out []Suggestion
	plans := slices.Clone(m.e.Catalog.Plans)
	slices.SortStableFunc(plans, func(a, b Plan) int { return a.Rank - b.Rank })
	cur := m.acct.Subscription
	for _, p := range plans {
		per := plan(p)
		if cur != nil && !cur.Trial && cur.ActiveAt(m.now()) && p.Code == cur.Plan {
			per = slices.DeleteFunc(slices.Clone(per), func(x BillingPeriod) bool { return x == cur.Period })
		}
		if len(per) > 0 {
			out = append(out, Suggestion{Kind: "plan", Code: p.Code, Periods: per})
		}
	}
	for _, a := range m.e.Catalog.AddOns {
		if addOn != nil && addOn(a) {
			out = append(out, Suggestion{Kind: "add_on", Code: a.Code})
		}
	}
	return out
}
