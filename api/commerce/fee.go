package commerce

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/bits"
)

// bpsDenominator is 100% in basis points (1 bp = 0.01%).
const bpsDenominator = 10_000

// maxGrossUpSteps bounds the gross-up solver. Each step multiplies the
// remaining shortfall by roughly the effective fee rate, so realistic
// schedules converge in a handful of steps.
const maxGrossUpSteps = 4096

// FeeBearer says who pays the payment fee.
type FeeBearer string

const (
	// FeeBearerMerchant: the customer pays the list price; the fee and its
	// VAT come out of the merchant's payout.
	FeeBearerMerchant FeeBearer = "merchant"
	// FeeBearerCustomer: the fee and its VAT are added to what the customer
	// pays, so the merchant receives the list price.
	FeeBearerCustomer FeeBearer = "customer"
)

// BearerRule names the configuration level that selected the fee bearer.
type BearerRule string

const (
	BearerRuleProduct      BearerRule = "product"
	BearerRuleCheckout     BearerRule = "checkout"
	BearerRuleStoreDefault BearerRule = "store_default"
)

// BearerSelection holds the fee bearer configured at each level. The most
// specific non-empty level wins: product, then checkout, then store default.
type BearerSelection struct {
	Product      FeeBearer `json:"product,omitempty"`
	Checkout     FeeBearer `json:"checkout,omitempty"`
	StoreDefault FeeBearer `json:"store_default,omitempty"`
}

// Resolve returns the effective bearer and the rule that selected it.
func (s BearerSelection) Resolve() (FeeBearer, BearerRule, error) {
	for _, l := range []struct {
		b    FeeBearer
		rule BearerRule
	}{{s.Product, BearerRuleProduct}, {s.Checkout, BearerRuleCheckout}, {s.StoreDefault, BearerRuleStoreDefault}} {
		switch l.b {
		case "":
			continue
		case FeeBearerMerchant, FeeBearerCustomer:
			return l.b, l.rule, nil
		default:
			return "", "", feeErr(FeeInvalidInput, "unknown fee bearer %q at %s level", l.b, l.rule)
		}
	}
	return "", "", feeErr(FeeBearerUnset, "no fee bearer set at product, checkout or store-default level")
}

// FeeSchedule is the fee a gateway charges on one channel. It is data loaded
// from configuration; core hard-codes no rates.
type FeeSchedule struct {
	Channel string `json:"channel"`
	// Version identifies the rate card (for example "2026-12"); it is copied
	// into every Breakdown for audit.
	Version string `json:"version"`
	// PercentBPS is the percentage fee in basis points (70 = 0.70%), 0–10000.
	PercentBPS int64 `json:"percent_bps"`
	// Fixed is a flat fee added to the percentage part.
	Fixed Amount `json:"fixed,omitzero"`
	// VATBPS is the VAT (PPN) charged on the fee, in basis points (1100 = 11%).
	VATBPS int64 `json:"vat_bps"`
	// Rounding applies to the percentage fee and to the VAT. Required.
	Rounding RoundingMode `json:"rounding"`
	// Min and Max clamp the fee before VAT; a zero Minor means no bound.
	Min Amount `json:"min,omitzero"`
	Max Amount `json:"max,omitzero"`
}

// FeeTable maps a channel to its schedule.
type FeeTable map[string]FeeSchedule

// LoadFeeSchedules decodes a JSON array of FeeSchedule and validates each.
func LoadFeeSchedules(r io.Reader) (FeeTable, error) {
	var list []FeeSchedule
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&list); err != nil {
		return nil, feeErr(FeeInvalidSchedule, "decode fee schedules: %v", err)
	}
	t := FeeTable{}
	for _, s := range list {
		if s.Channel == "" {
			return nil, feeErr(FeeInvalidSchedule, "fee schedule without channel")
		}
		if _, dup := t[s.Channel]; dup {
			return nil, feeErr(FeeInvalidSchedule, "duplicate fee schedule for channel %q", s.Channel)
		}
		if err := s.Validate(); err != nil {
			return nil, err
		}
		t[s.Channel] = s
	}
	return t, nil
}

// Validate checks rates, bounds and the rounding mode.
func (s FeeSchedule) Validate() error {
	switch {
	case s.PercentBPS < 0 || s.PercentBPS > bpsDenominator:
		return feeErr(FeeInvalidSchedule, "%s: percent_bps %d outside 0..%d", s.Channel, s.PercentBPS, bpsDenominator)
	case s.VATBPS < 0 || s.VATBPS > bpsDenominator:
		return feeErr(FeeInvalidSchedule, "%s: vat_bps %d outside 0..%d", s.Channel, s.VATBPS, bpsDenominator)
	case !s.Rounding.valid():
		return feeErr(FeeInvalidSchedule, "%s: rounding mode must be set explicitly", s.Channel)
	case s.Fixed.Minor < 0 || s.Min.Minor < 0 || s.Max.Minor < 0:
		return feeErr(FeeInvalidSchedule, "%s: fixed, min and max must not be negative", s.Channel)
	case s.Max.Minor > 0 && s.Min.Minor > s.Max.Minor:
		return feeErr(FeeInvalidSchedule, "%s: min fee exceeds max fee", s.Channel)
	}
	return nil
}

// FeeLine is one explained step of a Breakdown.
type FeeLine struct {
	Code   string `json:"code"`
	Amount Amount `json:"amount"`
	Detail string `json:"detail"`
}

// Breakdown is a fee quote in integer minor units. For every breakdown
// CustomerTotal − Fee − FeeVAT == MerchantNet.
type Breakdown struct {
	Channel         string       `json:"channel"`
	ScheduleVersion string       `json:"schedule_version"`
	Bearer          FeeBearer    `json:"bearer"`
	BearerRule      BearerRule   `json:"bearer_rule"`
	Rounding        RoundingMode `json:"rounding"`
	Subtotal        Amount       `json:"subtotal"`
	Fee             Amount       `json:"fee"`
	FeeVAT          Amount       `json:"fee_vat"`
	CustomerTotal   Amount       `json:"customer_total"`
	MerchantNet     Amount       `json:"merchant_net"`
	// Lines explain each figure so it can be read back line by line.
	Lines []FeeLine `json:"lines"`
}

// Quote computes who pays what for subtotal on channel. With a customer
// bearer the charged total is grossed up so that, after the gateway deducts
// fee and VAT from it, the merchant receives exactly the subtotal.
func Quote(subtotal Amount, channel string, bearer BearerSelection, s FeeSchedule) (Breakdown, error) {
	if err := subtotal.Validate(); err != nil {
		return Breakdown{}, feeErr(FeeInvalidInput, "%v", err)
	}
	if subtotal.Minor <= 0 {
		return Breakdown{}, feeErr(FeeInvalidInput, "subtotal must be greater than zero")
	}
	if s.Channel != "" && s.Channel != channel {
		return Breakdown{}, feeErr(FeeChannelMismatch, "schedule is for channel %q, not %q", s.Channel, channel)
	}
	if err := s.Validate(); err != nil {
		return Breakdown{}, err
	}
	for _, a := range []Amount{s.Fixed, s.Min, s.Max} {
		if a.Minor != 0 && a.Currency != subtotal.Currency {
			return Breakdown{}, feeErr(FeeInvalidSchedule, "%s: fee bound %s is not in %s", channel, a, subtotal.Currency)
		}
	}
	who, rule, err := bearer.Resolve()
	if err != nil {
		return Breakdown{}, err
	}
	total := subtotal.Minor
	if who == FeeBearerCustomer {
		if total, err = s.grossUp(subtotal.Minor); err != nil {
			return Breakdown{}, err
		}
	}
	fee, pct, vat, err := s.fee(total)
	if err != nil {
		return Breakdown{}, err
	}
	net := total - fee - vat
	if net < 0 {
		return Breakdown{}, feeErr(FeeExceedsSubtotal, "fee %d plus VAT %d exceeds subtotal %d", fee, vat, total)
	}
	cur := subtotal.Currency
	b := Breakdown{Channel: channel, ScheduleVersion: s.Version, Bearer: who, BearerRule: rule, Rounding: s.Rounding,
		Subtotal: subtotal, Fee: NewAmount(fee, cur), FeeVAT: NewAmount(vat, cur),
		CustomerTotal: NewAmount(total, cur), MerchantNet: NewAmount(net, cur)}
	b.Lines = []FeeLine{
		{"subtotal", b.Subtotal, "list price"},
		{"fee", b.Fee, fmt.Sprintf("%d bps of %d = %d (%s), plus fixed %d, clamped to min %d / max %d",
			s.PercentBPS, total, pct, s.Rounding, s.Fixed.Minor, s.Min.Minor, s.Max.Minor)},
		{"fee_vat", b.FeeVAT, fmt.Sprintf("%d bps of fee %d (%s)", s.VATBPS, fee, s.Rounding)},
		{"customer_total", b.CustomerTotal, fmt.Sprintf("%s bears the fee (%s rule)", who, rule)},
		{"merchant_net", b.MerchantNet, "customer total minus fee minus fee VAT"},
	}
	return b, nil
}

// fee returns the clamped fee, its percentage part and the VAT on it for a
// charged amount. All rounding of the calculator happens here.
func (s FeeSchedule) fee(charged int64) (fee, pct, vat int64, err error) {
	if pct, err = mulDivRound(charged, s.PercentBPS, bpsDenominator, s.Rounding); err != nil {
		return 0, 0, 0, err
	}
	if pct > math.MaxInt64-s.Fixed.Minor {
		return 0, 0, 0, feeErr(FeeOverflow, "fee overflows int64")
	}
	fee = pct + s.Fixed.Minor
	if s.Min.Minor > 0 && fee < s.Min.Minor {
		fee = s.Min.Minor
	}
	if s.Max.Minor > 0 && fee > s.Max.Minor {
		fee = s.Max.Minor
	}
	vat, err = mulDivRound(fee, s.VATBPS, bpsDenominator, s.Rounding)
	return fee, pct, vat, err
}

// grossUp returns the smallest charged amount whose net (charged − fee −
// VAT) equals want. Because the fee grows by at most one unit per unit
// charged (rates are capped at 100%), the net grows by at most one per step,
// so jumping ahead by the current shortfall can never skip the first exact
// solution. The search starts at want, whose net is at most want.
func (s FeeSchedule) grossUp(want int64) (int64, error) {
	if s.Max.Minor == 0 && s.PercentBPS*(bpsDenominator+s.VATBPS) >= bpsDenominator*bpsDenominator {
		return 0, feeErr(FeeNoGrossUp,
			"fee of %d bps plus %d bps VAT takes 100%% or more of every payment; no customer total leaves the subtotal",
			s.PercentBPS, s.VATBPS)
	}
	c := want
	for range maxGrossUpSteps {
		fee, _, vat, err := s.fee(c)
		if err != nil {
			return 0, err
		}
		short := want - (c - fee - vat)
		if short <= 0 {
			// short < 0 cannot happen at the first c with net >= want.
			return c, nil
		}
		if c > math.MaxInt64-short {
			return 0, feeErr(FeeOverflow, "grossed-up total for %d overflows int64", want)
		}
		c += short
	}
	return 0, feeErr(FeeNoGrossUp, "gross-up for %d did not converge in %d steps; the effective fee rate is too high",
		want, maxGrossUpSteps)
}

// mulDivRound returns x*num/den rounded with mode, for x >= 0 and num, den > 0,
// using 128-bit intermediates so large amounts overflow loudly, never silently.
func mulDivRound(x, num, den int64, mode RoundingMode) (int64, error) {
	if x < 0 || num < 0 || den <= 0 {
		return 0, feeErr(FeeInvalidInput, "negative value in fee arithmetic")
	}
	hi, lo := bits.Mul64(uint64(x), uint64(num))
	if hi >= uint64(den) {
		return 0, feeErr(FeeOverflow, "%d × %d / %d overflows int64", x, num, den)
	}
	q, r := bits.Div64(hi, lo, uint64(den))
	up := false
	switch mode {
	case RoundExact:
		if r != 0 {
			return 0, feeErr(FeeInexact, "%d × %d / %d is not a whole minor unit", x, num, den)
		}
	case RoundDown:
	case RoundUp:
		up = r != 0
	case RoundHalfUp:
		up = 2*r >= uint64(den)
	case RoundHalfEven:
		up = 2*r > uint64(den) || 2*r == uint64(den) && q%2 == 1
	default:
		return 0, feeErr(FeeInvalidSchedule, "rounding mode must be set explicitly")
	}
	if up {
		q++
	}
	if q > math.MaxInt64 {
		return 0, feeErr(FeeOverflow, "%d × %d / %d overflows int64", x, num, den)
	}
	return int64(q), nil
}

// FeeErrorCode classifies a FeeError.
type FeeErrorCode string

const (
	FeeInvalidInput    FeeErrorCode = "invalid_input"
	FeeInvalidSchedule FeeErrorCode = "invalid_schedule"
	FeeChannelMismatch FeeErrorCode = "channel_mismatch"
	FeeBearerUnset     FeeErrorCode = "bearer_unset"
	FeeOverflow        FeeErrorCode = "overflow"
	FeeInexact         FeeErrorCode = "inexact"
	FeeExceedsSubtotal FeeErrorCode = "fee_exceeds_subtotal"
	FeeNoGrossUp       FeeErrorCode = "no_gross_up"
)

// FeeError is the typed error of the fee calculator; match it with errors.As.
type FeeError struct {
	Code    FeeErrorCode `json:"code"`
	Message string       `json:"message"`
}

func (e *FeeError) Error() string { return "commerce fee: " + string(e.Code) + ": " + e.Message }

func feeErr(code FeeErrorCode, format string, args ...any) error {
	return &FeeError{Code: code, Message: fmt.Sprintf(format, args...)}
}
