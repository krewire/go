package commerce

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
)

// Merchant plans are what a merchant subscribes to in order to run a store.
// They are deliberately separate from model.Tier, which describes Krewire's
// own ecosystem tiers. Plans carry no prices: prices change over time and
// live with the application's billing configuration, not in core.

// BillingPeriod is how often a plan or add-on is billed.
type BillingPeriod string

const (
	PeriodMonthly BillingPeriod = "monthly"
	PeriodAnnual  BillingPeriod = "annual"
)

func (p BillingPeriod) valid() bool { return p == PeriodMonthly || p == PeriodAnnual }

// rank orders periods so that monthly → annual counts as an upgrade.
func (p BillingPeriod) rank() int {
	if p == PeriodAnnual {
		return 1
	}
	return 0
}

// FeatureKind is "flag" (on or off) or "quota" (a counted limit).
type FeatureKind string

const (
	FeatureFlag  FeatureKind = "flag"
	FeatureQuota FeatureKind = "quota"
)

// QuotaReset says when a quota's usage counter starts again.
type QuotaReset string

const (
	// ResetNever counts for the lifetime of the merchant (number of stores).
	ResetNever QuotaReset = "never"
	// ResetMonthly starts a new window every month on the subscription's
	// start day (clamped to the month's last day, so Jan 31 → Feb 28).
	ResetMonthly QuotaReset = "monthly"
)

// Feature declares one entry of the feature matrix.
type Feature struct {
	Key         string      `json:"key"`
	Kind        FeatureKind `json:"kind"`
	Reset       QuotaReset  `json:"reset,omitempty"`
	Description string      `json:"description,omitempty"`
}

// Limit is a quota limit: a maximum, or unlimited. Unlimited is an explicit
// flag, never a magic number. The zero Limit allows nothing. In JSON it is a
// non-negative integer or the string "unlimited".
type Limit struct {
	Max       int64
	Unlimited bool
}

// UnlimitedLimit is the Limit without a maximum.
var UnlimitedLimit = Limit{Unlimited: true}

// MaxLimit returns a Limit of n.
func MaxLimit(n int64) Limit { return Limit{Max: n} }

// Allows reports whether used+n stays within the limit.
func (l Limit) Allows(used, n int64) bool { return l.Unlimited || used+n <= l.Max }

// Remaining is the limit minus used, never negative; unlimited stays unlimited.
func (l Limit) Remaining(used int64) Limit {
	if l.Unlimited {
		return l
	}
	return Limit{Max: max(l.Max-used, 0)}
}

// Less reports whether l allows strictly less than o.
func (l Limit) Less(o Limit) bool {
	return !l.Unlimited && (o.Unlimited || l.Max < o.Max)
}

func (l Limit) String() string {
	if l.Unlimited {
		return "unlimited"
	}
	return strconv.FormatInt(l.Max, 10)
}

// MarshalJSON writes a number or "unlimited".
func (l Limit) MarshalJSON() ([]byte, error) {
	if l.Unlimited {
		return []byte(`"unlimited"`), nil
	}
	return strconv.AppendInt(nil, l.Max, 10), nil
}

// UnmarshalJSON reads a non-negative integer or "unlimited".
func (l *Limit) UnmarshalJSON(b []byte) error {
	if string(b) == `"unlimited"` {
		*l = UnlimitedLimit
		return nil
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil || n < 0 {
		return fmt.Errorf("limit must be a non-negative integer or \"unlimited\", got %s", b)
	}
	*l = Limit{Max: n}
	return nil
}

// AddOnGrant is a plan rule that includes an add-on with the plan, for
// example "cs_console with the annual pro plan". Periods empty means every
// period. Plan rules apply only while the plan is active and paid (not in a
// trial unless InTrial is set).
type AddOnGrant struct {
	AddOn   string          `json:"add_on"`
	Periods []BillingPeriod `json:"periods,omitempty"`
	InTrial bool            `json:"in_trial,omitempty"`
}

// Plan is a merchant plan: its code, billing periods and feature set, all as
// data. Rank orders plans for upgrades and downgrades (higher is more).
type Plan struct {
	Code     string           `json:"code"`
	Name     string           `json:"name,omitempty"`
	Rank     int              `json:"rank"`
	Periods  []BillingPeriod  `json:"periods"`
	Flags    []string         `json:"flags,omitempty"`
	Quotas   map[string]Limit `json:"quotas,omitempty"`
	Includes []AddOnGrant     `json:"includes,omitempty"`
}

// AddOnBilling is how an add-on is bought.
type AddOnBilling string

const (
	// AddOnOnce is bought once and owned for good.
	AddOnOnce AddOnBilling = "once"
	// AddOnPerPeriod is bought for a period and must be renewed.
	AddOnPerPeriod AddOnBilling = "per_period"
)

// AddOn is an entitlement separate from the plan. Flags lists the features
// it unlocks, so Can also considers add-ons.
type AddOn struct {
	Code    string       `json:"code"`
	Name    string       `json:"name,omitempty"`
	Billing AddOnBilling `json:"billing"`
	Flags   []string     `json:"flags,omitempty"`
}

// PlanCatalog is the whole plan configuration: the feature matrix, plans,
// add-ons and trial settings. Load it with LoadPlanCatalog.
type PlanCatalog struct {
	Features []Feature `json:"features"`
	Plans    []Plan    `json:"plans"`
	AddOns   []AddOn   `json:"add_ons,omitempty"`
	// TrialDays is the trial length; TrialPlan is the plan whose features a
	// trial gets. A store on a trial can never publish or go live.
	TrialDays int    `json:"trial_days,omitempty"`
	TrialPlan string `json:"trial_plan,omitempty"`
}

// LoadPlanCatalog decodes and validates a plan catalog from JSON. Unknown
// keys (a "price", for example) are rejected: prices do not belong in core.
func LoadPlanCatalog(r io.Reader) (*PlanCatalog, error) {
	var c PlanCatalog
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		var f fieldErrs
		f.add("plans", "decode", err.Error())
		return nil, f.err()
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Validate checks codes, references between features, plans and add-ons,
// and the trial settings.
func (c *PlanCatalog) Validate() error {
	var f fieldErrs
	kinds := map[string]FeatureKind{}
	for i, ft := range c.Features {
		p := fmt.Sprintf("features[%d]", i)
		switch {
		case !codePattern.MatchString(ft.Key):
			f.add(p+".key", "invalid", "must be snake_case")
		case kinds[ft.Key] != "":
			f.add(p+".key", "duplicate", "duplicate feature "+ft.Key)
		}
		switch {
		case ft.Kind == FeatureFlag && ft.Reset == "":
		case ft.Kind == FeatureQuota && (ft.Reset == ResetNever || ft.Reset == ResetMonthly):
		default:
			f.add(p, "invalid", "kind must be flag, or quota with reset never or monthly")
		}
		kinds[ft.Key] = ft.Kind
	}
	addOns := map[string]bool{}
	for i, a := range c.AddOns {
		p := fmt.Sprintf("add_ons[%d]", i)
		if !codePattern.MatchString(a.Code) || addOns[a.Code] {
			f.add(p+".code", "invalid", "must be a unique snake_case code")
		}
		if a.Billing != AddOnOnce && a.Billing != AddOnPerPeriod {
			f.add(p+".billing", "invalid", "must be once or per_period")
		}
		checkFlags(&f, p, a.Flags, kinds)
		addOns[a.Code] = true
	}
	plans := map[string]bool{}
	for i, pl := range c.Plans {
		p := fmt.Sprintf("plans[%d]", i)
		if !codePattern.MatchString(pl.Code) || plans[pl.Code] {
			f.add(p+".code", "invalid", "must be a unique snake_case code")
		}
		plans[pl.Code] = true
		if len(pl.Periods) == 0 {
			f.add(p+".periods", "required", "needs at least one billing period")
		}
		for _, per := range pl.Periods {
			if !per.valid() {
				f.add(p+".periods", "invalid", fmt.Sprintf("unknown period %q", per))
			}
		}
		checkFlags(&f, p, pl.Flags, kinds)
		for k := range pl.Quotas {
			if kinds[k] != FeatureQuota {
				f.add(p+".quotas."+k, "unknown_feature", "not a declared quota feature")
			}
		}
		for j, g := range pl.Includes {
			if !addOns[g.AddOn] {
				f.add(fmt.Sprintf("%s.includes[%d]", p, j), "unknown_add_on", "unknown add-on "+g.AddOn)
			}
		}
	}
	if c.TrialDays < 0 || (c.TrialDays > 0) != (c.TrialPlan != "") || (c.TrialPlan != "" && !plans[c.TrialPlan]) {
		f.add("trial", "invalid", "trial_days > 0 needs a known trial_plan, and the reverse")
	}
	return f.err()
}

func checkFlags(f *fieldErrs, prefix string, flags []string, kinds map[string]FeatureKind) {
	for _, k := range flags {
		if kinds[k] != FeatureFlag {
			f.add(prefix+".flags", "unknown_feature", k+" is not a declared flag feature")
		}
	}
}

// Plan returns the plan with code.
func (c *PlanCatalog) Plan(code string) (Plan, bool) {
	i := slices.IndexFunc(c.Plans, func(p Plan) bool { return p.Code == code })
	if i < 0 {
		return Plan{}, false
	}
	return c.Plans[i], true
}

// AddOn returns the add-on with code.
func (c *PlanCatalog) AddOn(code string) (AddOn, bool) {
	i := slices.IndexFunc(c.AddOns, func(a AddOn) bool { return a.Code == code })
	if i < 0 {
		return AddOn{}, false
	}
	return c.AddOns[i], true
}

// Feature returns the declared feature key.
func (c *PlanCatalog) Feature(key string) (Feature, bool) {
	i := slices.IndexFunc(c.Features, func(f Feature) bool { return f.Key == key })
	if i < 0 {
		return Feature{}, false
	}
	return c.Features[i], true
}

// grants reports whether the plan rule includes the add-on for period.
func (g AddOnGrant) grants(period BillingPeriod, trial bool) bool {
	if trial && !g.InTrial {
		return false
	}
	return len(g.Periods) == 0 || slices.Contains(g.Periods, period)
}

func (g AddOnGrant) describe(plan string) string {
	s := "plan " + plan
	if len(g.Periods) > 0 {
		s += fmt.Sprint(" ", g.Periods)
	}
	return s + " includes add-on " + g.AddOn
}
