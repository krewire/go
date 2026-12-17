package commerce

import (
	"fmt"
	"math/bits"
	"net/url"
	"strings"
	"time"
)

// CommissionBase selects the amount an affiliate commission is computed on.
type CommissionBase string

const (
	// BaseGoodsAfterDiscount is the order total after discounts, before
	// payment fees (the default).
	BaseGoodsAfterDiscount CommissionBase = "goods_after_discount"
	// BaseCustomerPaid includes payment fees the customer bore.
	BaseCustomerPaid CommissionBase = "customer_paid"
	// BaseMerchantNet is what the merchant receives after payment fees.
	BaseMerchantNet CommissionBase = "merchant_net"
)

// Affiliate is a promoter registered in a program. CustomerKeys are the
// promoter's own normalised emails and phones; a buyer with one of them is a
// self-referral.
type Affiliate struct {
	ID           string   `json:"id"`
	Code         string   `json:"code"`
	CustomerKeys []string `json:"customer_keys,omitempty"`
	Disabled     bool     `json:"disabled,omitempty"`
}

// AffiliateProgram is a store's affiliate configuration. Rates are basis
// points (1000 = 10%).
type AffiliateProgram struct {
	Store          string           `json:"store"`
	DefaultRateBPS int64            `json:"default_rate_bps"`
	ProductRates   map[string]int64 `json:"product_rates,omitempty"`
	Window         time.Duration    `json:"window"`
	Base           CommissionBase   `json:"base,omitempty"`
	Rounding       RoundingMode     `json:"rounding"`
	Affiliates     []Affiliate      `json:"affiliates"`
}

// Validate checks rates, window, base and rounding.
func (p AffiliateProgram) Validate() error {
	var f fieldErrs
	if p.DefaultRateBPS < 0 || p.DefaultRateBPS > bpsDenominator {
		f.add("default_rate_bps", "out_of_range", "rate must be 0..10000 bps")
	}
	for id, r := range p.ProductRates {
		if r < 0 || r > bpsDenominator {
			f.add("product_rates."+id, "out_of_range", "rate must be 0..10000 bps")
		}
	}
	if p.Window <= 0 {
		f.add("window", "required", "attribution window must be positive")
	}
	switch p.Base {
	case "", BaseGoodsAfterDiscount, BaseCustomerPaid, BaseMerchantNet:
	default:
		f.add("base", "invalid", fmt.Sprintf("unknown commission base %q", p.Base))
	}
	if !p.Rounding.valid() {
		f.add("rounding", "required", "rounding mode must be set explicitly")
	}
	codes := map[string]bool{}
	for i, a := range p.Affiliates {
		c := NormalizeCouponCode(a.Code)
		if a.ID == "" || c == "" {
			f.add(fmt.Sprintf("affiliates[%d]", i), "required", "affiliate needs an ID and a code")
		} else if codes[c] {
			f.add(fmt.Sprintf("affiliates[%d].code", i), "duplicate", "code already used")
		}
		codes[c] = true
	}
	return f.err()
}

// ReferralSource says how a referral arrived.
type ReferralSource string

const (
	ReferralLink ReferralSource = "link"
	ReferralCode ReferralSource = "code"
)

// Referral is one touch: a referral link visit or a code typed at checkout.
type Referral struct {
	Code   string         `json:"code"`
	Source ReferralSource `json:"source"`
	URL    string         `json:"url,omitempty"`
	At     time.Time      `json:"at"`
}

// ReferralFromLink reads the referral code from query parameter param of a
// visited link.
func ReferralFromLink(rawURL, param string, at time.Time) (Referral, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Referral{}, &ValidationError{Fields: []FieldError{{Field: "url", Code: "invalid", Message: err.Error()}}}
	}
	code := strings.TrimSpace(u.Query().Get(param))
	if code == "" {
		return Referral{}, &ValidationError{Fields: []FieldError{{Field: "url", Code: "no_referral_code",
			Message: "link has no " + param + " parameter"}}}
	}
	return Referral{Code: code, Source: ReferralLink, URL: rawURL, At: at}, nil
}

// ReferralTrace explains what happened to one referral.
type ReferralTrace struct {
	Referral  Referral   `json:"referral"`
	Affiliate string     `json:"affiliate,omitempty"`
	Counted   bool       `json:"counted"`
	Rule      CollabRule `json:"rule"`
	Detail    string     `json:"detail"`
}

// Attribution is the outcome of Attribute, with every referral explained.
type Attribution struct {
	Attributed bool            `json:"attributed"`
	Affiliate  string          `json:"affiliate,omitempty"`
	Winner     *Referral       `json:"winner,omitempty"`
	Rule       CollabRule      `json:"rule"`
	Detail     string          `json:"detail"`
	Referrals  []ReferralTrace `json:"referrals"`
}

// Attribute picks the affiliate credited for an order placed at orderAt by
// the buyer with customerKey (rules A1–A6).
func (p AffiliateProgram) Attribute(refs []Referral, customerKey string, orderAt time.Time) Attribution {
	byCode := map[string]Affiliate{}
	for _, a := range p.Affiliates {
		byCode[NormalizeCouponCode(a.Code)] = a
	}
	at := Attribution{Rule: RuleNoReferral, Detail: "no referral counted", Referrals: []ReferralTrace{}}
	win := -1
	for i, r := range refs {
		tr := ReferralTrace{Referral: r}
		a, ok := byCode[NormalizeCouponCode(r.Code)]
		tr.Affiliate = a.ID
		switch {
		case !ok:
			tr.Rule, tr.Detail = RuleReferralCode, fmt.Sprintf("unknown code %q", r.Code)
		case a.Disabled:
			tr.Rule, tr.Detail = RuleAffiliateDisabled, "affiliate "+a.ID+" is disabled"
		case r.At.After(orderAt):
			tr.Rule, tr.Detail = RuleAttributionWindow, "referral is after the order"
		case orderAt.Sub(r.At) > p.Window:
			tr.Rule, tr.Detail = RuleAttributionWindow, fmt.Sprintf("referral is %s before the order; window is %s",
				orderAt.Sub(r.At), p.Window)
		case customerKey != "" && containsKey(a.CustomerKeys, customerKey):
			tr.Rule, tr.Detail = RuleSelfReferral, "buyer is affiliate "+a.ID
		default:
			tr.Counted, tr.Rule, tr.Detail = true, RuleLastClick, "counted"
			if win < 0 || !r.At.Before(refs[win].At) {
				win = i
			}
		}
		at.Referrals = append(at.Referrals, tr)
	}
	if win >= 0 {
		w := refs[win]
		at.Attributed, at.Winner, at.Affiliate = true, &w, at.Referrals[win].Affiliate
		at.Rule, at.Detail = RuleLastClick, fmt.Sprintf("last counted referral (%s %q at %s)", w.Source, w.Code,
			w.At.Format(time.RFC3339))
		for i := range at.Referrals {
			if at.Referrals[i].Counted && i != win {
				at.Referrals[i].Detail = "counted, superseded by a later referral"
			}
		}
	} else {
		for _, tr := range at.Referrals {
			if tr.Rule == RuleSelfReferral {
				at.Rule, at.Detail = RuleSelfReferral, "the only counting referral was a self-referral"
			}
		}
	}
	return at
}

func containsKey(keys []string, k string) bool {
	for _, x := range keys {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(k)) {
			return true
		}
	}
	return false
}

// CommissionLine is one order line's share of a commission.
type CommissionLine struct {
	ProductID  string     `json:"product_id,omitempty"`
	LineTotal  Amount     `json:"line_total"`
	Allocated  Amount     `json:"allocated"`
	RateBPS    int64      `json:"rate_bps"`
	RateRule   string     `json:"rate_rule"`
	Commission Amount     `json:"commission"`
	Rule       CollabRule `json:"rule"`
}

// CommissionCalc is a commission computed from an order, line by line.
type CommissionCalc struct {
	Base       CommissionBase   `json:"base"`
	BaseAmount Amount           `json:"base_amount"`
	Rounding   RoundingMode     `json:"rounding"`
	Lines      []CommissionLine `json:"lines"`
	Total      Amount           `json:"total"`
	Rules      []CollabRule     `json:"rules"`
}

// Commission computes the affiliate commission of o (rules C1–C5). It reads
// only the order's own lines and totals, never the current catalog.
func (p AffiliateProgram) Commission(o Order) (CommissionCalc, error) {
	if err := p.Validate(); err != nil {
		return CommissionCalc{}, err
	}
	base := p.Base
	if base == "" {
		base = BaseGoodsAfterDiscount
	}
	amt := o.Totals.Total
	switch base {
	case BaseCustomerPaid:
		amt = o.Totals.CustomerTotal
	case BaseMerchantNet:
		amt = o.Totals.MerchantNet
	}
	cur := amt.Currency
	c := CommissionCalc{Base: base, BaseAmount: amt, Rounding: p.Rounding, Total: NewAmount(0, cur),
		Rules: []CollabRule{RuleCommissionBase, RuleProductRate, RuleBaseAllocation, RuleCommissionRound,
			RuleOrderSnapshot}}
	weights := make([]int64, len(o.Lines))
	for i, l := range o.Lines {
		weights[i] = l.Total.Minor
	}
	alloc, err := allocate(amt.Minor, weights)
	if err != nil {
		return CommissionCalc{}, err
	}
	for i, l := range o.Lines {
		rate, rule := p.DefaultRateBPS, "default"
		if r, ok := p.ProductRates[l.ProductID]; ok {
			rate, rule = r, "product"
		}
		n, err := mulDivRound(alloc[i], rate, bpsDenominator, p.Rounding)
		if err != nil {
			return CommissionCalc{}, err
		}
		c.Lines = append(c.Lines, CommissionLine{ProductID: l.ProductID, LineTotal: l.Total,
			Allocated: NewAmount(alloc[i], cur), RateBPS: rate, RateRule: rule, Commission: NewAmount(n, cur),
			Rule: RuleCommissionRound})
		c.Total.Minor += n
	}
	return c, nil
}

// allocate splits total over weights proportionally in integers: floor
// shares, then one unit each to the largest remainders (earlier on ties).
func allocate(total int64, weights []int64) ([]int64, error) {
	var sum int64
	for _, w := range weights {
		if w < 0 {
			return nil, ledgerErr(LedgerInvalidEntry, "negative line total")
		}
		sum += w
	}
	out := make([]int64, len(weights))
	if sum == 0 || total <= 0 {
		return out, nil
	}
	rems := make([]int64, len(weights))
	left := total
	for i, w := range weights {
		hi, lo := bits.Mul64(uint64(total), uint64(w))
		q, r := bits.Div64(hi, lo, uint64(sum)) // q <= total, no overflow
		out[i], rems[i], left = int64(q), int64(r), left-int64(q)
	}
	for ; left > 0; left-- {
		best := -1
		for i := range weights {
			if best < 0 || rems[i] > rems[best] {
				best = i
			}
		}
		out[best]++
		rems[best] = -1
	}
	return out, nil
}
