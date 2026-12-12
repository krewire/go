package commerce

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Shipping rates are always quoted by a RateProvider, never assumed: the
// package holds no tariff table. A checkout either charges a quote stored on
// the order or records that shipping will be arranged later.

// Parcel is what is shipped: weight in grams and outer dimensions in
// millimetres (zero dimensions mean "unknown"). Value is the declared goods
// value some providers require for insurance and cash on delivery.
type Parcel struct {
	WeightGrams int64  `json:"weight_grams"`
	LengthMM    int64  `json:"length_mm,omitempty"`
	WidthMM     int64  `json:"width_mm,omitempty"`
	HeightMM    int64  `json:"height_mm,omitempty"`
	Value       Amount `json:"value,omitzero"`
}

// maxParcelGrams and maxParcelMM bound inputs so integer maths cannot
// overflow (1 t and 10 m per side).
const (
	maxParcelGrams = 1_000_000_000
	maxParcelMM    = 10_000
)

// RateRequest asks a provider for courier options. Origin and Destination
// carry the provider's area ID (from AreaSearcher) and/or postal code.
// Couriers is the provider's courier codes; empty means the provider default.
type RateRequest struct {
	Origin      Address  `json:"origin"`
	Destination Address  `json:"destination"`
	Parcel      Parcel   `json:"parcel"`
	Couriers    []string `json:"couriers,omitempty"`
}

// Validate checks the request before any provider is called.
func (r RateRequest) Validate() error {
	var f fieldErrs
	for _, side := range []struct {
		at string
		a  Address
	}{{"origin", r.Origin}, {"destination", r.Destination}} {
		if strings.TrimSpace(side.a.AreaID) == "" && strings.TrimSpace(side.a.PostalCode) == "" {
			f.add(side.at, "required", "an area ID or postal code is required")
		}
	}
	p := r.Parcel
	if p.WeightGrams <= 0 || p.WeightGrams > maxParcelGrams {
		f.add("parcel.weight_grams", "out_of_range", fmt.Sprintf("must be 1-%d grams", maxParcelGrams))
	}
	for at, v := range map[string]int64{"length_mm": p.LengthMM, "width_mm": p.WidthMM, "height_mm": p.HeightMM} {
		if v < 0 || v > maxParcelMM {
			f.add("parcel."+at, "out_of_range", fmt.Sprintf("must be 0-%d mm", maxParcelMM))
		}
	}
	if !p.Value.IsZero() {
		if err := p.Value.Validate(); err != nil || p.Value.Minor < 0 {
			f.add("parcel.value", "invalid", "must be a non-negative amount in a supported currency")
		}
	}
	return f.err()
}

// ETA is a delivery estimate range. Unit is "days" or "hours"; zero Min and
// Max mean the provider gave no parsable range, and Text keeps its wording.
type ETA struct {
	Min  int    `json:"min,omitempty"`
	Max  int    `json:"max,omitempty"`
	Unit string `json:"unit,omitempty"`
	Text string `json:"text,omitempty"`
}

var etaNumbers = regexp.MustCompile(`[0-9]+`)

// ParseETA reads estimates such as "2 - 3", "1-2 HARI" or "3 days". Unit is
// used when the text names none; "jam"/"hour" means hours.
func ParseETA(text, unit string) ETA {
	e := ETA{Text: strings.TrimSpace(text), Unit: strings.ToLower(strings.TrimSpace(unit))}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "hour") || strings.Contains(lower, "jam"):
		e.Unit = "hours"
	case e.Unit == "" || strings.HasPrefix(e.Unit, "day") || e.Unit == "hari":
		e.Unit = "days"
	}
	nums := etaNumbers.FindAllString(text, 2)
	for i, n := range nums {
		v, err := strconv.Atoi(n)
		if err != nil || v > 365 {
			return ETA{Text: e.Text, Unit: e.Unit}
		}
		if i == 0 {
			e.Min, e.Max = v, v
		} else if v >= e.Min {
			e.Max = v
		}
	}
	return e
}

// RateInputs records what a quote was computed from, so an agent can explain
// to a buyer why two shipping costs differ.
type RateInputs struct {
	Provider              string `json:"provider"`
	OriginAreaID          string `json:"origin_area_id,omitempty"`
	DestinationAreaID     string `json:"destination_area_id,omitempty"`
	OriginPostalCode      string `json:"origin_postal_code,omitempty"`
	DestinationPostalCode string `json:"destination_postal_code,omitempty"`
	ActualGrams           int64  `json:"actual_grams"`
	VolumetricGrams       int64  `json:"volumetric_grams,omitempty"`
	// ChargeableGrams is the rounded weight sent to the provider.
	ChargeableGrams int64 `json:"chargeable_grams"`
	// WeightRule describes the rounding applied; WeightRuleSource is
	// "provider" when the provider returned it, "config" when the store
	// configured it, or "none" (actual grams were sent).
	WeightRule       string `json:"weight_rule"`
	WeightRuleSource string `json:"weight_rule_source"`
}

// Rate is one quoted courier service. Price is integer money. QuoteID and
// ExpiresAt are set by ShippingQuoter; an expired rate must be quoted again.
type Rate struct {
	QuoteID     string     `json:"quote_id"`
	Provider    string     `json:"provider"`
	Courier     string     `json:"courier"`
	CourierName string     `json:"courier_name,omitempty"`
	Service     string     `json:"service"`
	ServiceName string     `json:"service_name,omitempty"`
	Price       Amount     `json:"price"`
	ETA         ETA        `json:"eta"`
	QuotedAt    time.Time  `json:"quoted_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	Inputs      RateInputs `json:"inputs"`
}

// Expired reports whether the quote can no longer be charged at now.
func (r Rate) Expired(now time.Time) bool { return !now.Before(r.ExpiresAt) }

// RateProvider quotes courier options. Implementations call a carrier or an
// aggregator, or apply a store's own fixed table (FixedRateProvider); they
// must return integer prices and a *RateError on failure, never a default.
type RateProvider interface {
	Name() string
	Rates(ctx context.Context, req RateRequest) ([]Rate, error)
}

// Area is one result of a provider area search. ID is what RateRequest
// addresses carry in AreaID.
type Area struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Province   string `json:"province,omitempty"`
	City       string `json:"city,omitempty"`
	District   string `json:"district,omitempty"`
	PostalCode string `json:"postal_code,omitempty"`
}

// AreaSearcher is the optional area lookup of a RateProvider. Each provider
// has its own area IDs, so IDs are only valid with the provider that issued
// them.
type AreaSearcher interface {
	SearchAreas(ctx context.Context, query string, limit int) ([]Area, error)
}

// ErrShippingUnavailable classifies a provider failure (timeout, transport,
// rejection or unreadable response). Map it to HTTP 502. No price is assumed
// when it occurs.
var ErrShippingUnavailable = errors.New("commerce: shipping rates unavailable")

// RateErrorKind is the stable machine-readable cause of a RateError.
type RateErrorKind string

const (
	RateTimeout         RateErrorKind = "timeout"
	RateTransport       RateErrorKind = "transport"
	RateRejected        RateErrorKind = "rejected"
	RateInvalidResponse RateErrorKind = "invalid_response"
	RateNoRates         RateErrorKind = "no_rates"
)

// RateError is the concrete ErrShippingUnavailable.
type RateError struct {
	Provider string        `json:"provider"`
	Kind     RateErrorKind `json:"kind"`
	// Status is the provider's HTTP status, when there was one.
	Status  int    `json:"status,omitempty"`
	Message string `json:"message"`
	Err     error  `json:"-"`
}

func (e *RateError) Error() string {
	s := fmt.Sprintf("commerce: shipping provider %s: %s: %s", e.Provider, e.Kind, e.Message)
	if e.Status != 0 {
		s += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	return s
}

// Is makes errors.Is(err, ErrShippingUnavailable) true.
func (e *RateError) Is(target error) bool { return target == ErrShippingUnavailable }

func (e *RateError) Unwrap() error { return e.Err }

// rateErrorOf wraps err as a *RateError, classifying context deadlines as
// timeouts.
func rateErrorOf(provider string, err error) *RateError {
	var re *RateError
	if errors.As(err, &re) {
		return re
	}
	kind := RateTransport
	if errors.Is(err, context.DeadlineExceeded) {
		kind = RateTimeout
	}
	return &RateError{Provider: provider, Kind: kind, Message: err.Error(), Err: err}
}
