package commerce

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/errs"
)

// Shipping quote defaults. Providers publish no quote validity, so the TTL is
// the store's policy: a checkout charges a quote only until it expires.
const (
	DefaultQuoteTTL        = 30 * time.Minute
	DefaultRateCacheTTL    = 5 * time.Minute
	DefaultShippingTimeout = 10 * time.Second
)

// Quote lookup errors. Map both to HTTP 422 at checkout: the buyer must be
// quoted again.
var (
	ErrQuoteNotFound = errors.New("commerce: shipping quote not found")
	ErrQuoteExpired  = errors.New("commerce: shipping quote expired")
)

// QuoteLookup finds an issued quote by ID. Checkout depends only on this.
type QuoteLookup interface {
	GetQuote(ctx context.Context, id string) (Rate, error)
}

// QuoteStore keeps issued quotes until they expire.
type QuoteStore interface {
	QuoteLookup
	SaveQuotes(ctx context.Context, rates []Rate) error
}

// MemoryQuoteStore is an in-process QuoteStore; expired quotes are pruned on
// save. Use a shared store when checkout runs on several instances.
type MemoryQuoteStore struct {
	mu     sync.Mutex
	quotes map[string]Rate
}

// SaveQuotes stores rates by QuoteID.
func (s *MemoryQuoteStore) SaveQuotes(_ context.Context, rates []Rate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quotes == nil {
		s.quotes = map[string]Rate{}
	}
	var latest time.Time
	for _, r := range rates {
		s.quotes[r.QuoteID] = r
		if r.QuotedAt.After(latest) {
			latest = r.QuotedAt
		}
	}
	for id, r := range s.quotes {
		if r.Expired(latest) {
			delete(s.quotes, id)
		}
	}
	return nil
}

// GetQuote returns the quote or ErrQuoteNotFound. Expiry is the caller's
// check, at the caller's clock.
func (s *MemoryQuoteStore) GetQuote(_ context.Context, id string) (Rate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.quotes[id]
	if !ok {
		return Rate{}, ErrQuoteNotFound
	}
	return r, nil
}

// ShippingQuoter asks a RateProvider for rates, applies the configured weight
// rounding, issues quote IDs with an expiry and caches identical requests.
//
// Failure behaviour is explicit: every provider call runs under Timeout and a
// failure returns a *RateError. Fallback, when set, is asked only after a
// timeout, transport error, unreadable response or empty result, and must
// itself quote (for example the store's own FixedRateProvider). No price is
// ever assumed.
type ShippingQuoter struct {
	Provider RateProvider
	Fallback RateProvider
	Weights  WeightRules
	Quotes   QuoteStore
	// QuoteTTL is how long an issued quote may be charged; default
	// DefaultQuoteTTL. CacheTTL reuses identical quotes (same IDs and
	// expiry) for at most this long, capped by quote expiry; default
	// DefaultRateCacheTTL, negative disables. Timeout bounds each provider
	// call; default DefaultShippingTimeout.
	QuoteTTL time.Duration
	CacheTTL time.Duration
	Timeout  time.Duration
	// Now and NewQuoteID default to time.Now and a random "SHQ-" ID.
	Now        func() time.Time
	NewQuoteID func() (string, error)

	mu    sync.Mutex
	cache map[string]cachedRates
}

type cachedRates struct {
	rates []Rate
	until time.Time
}

// Quote returns rates for req sorted by price, each with a stored quote ID.
// Couriers with different weight rules are quoted in separate calls so each
// is sent its own chargeable weight.
func (q *ShippingQuoter) Quote(ctx context.Context, req RateRequest) ([]Rate, error) {
	if q.Provider == nil || q.Quotes == nil {
		return nil, errs.UsageError("shipping: Provider and Quotes are required")
	}
	if err := q.Weights.Validate(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	var out []Rate
	for _, g := range q.groups(req.Couriers) {
		greq := req
		greq.Couriers = g.couriers
		rates, err := q.quoteGroup(ctx, greq, g.rule, g.configured)
		if err != nil {
			return nil, err
		}
		out = append(out, rates...)
	}
	slices.SortStableFunc(out, func(a, b Rate) int {
		if a.Price.Minor != b.Price.Minor {
			return int(min(max(a.Price.Minor-b.Price.Minor, -1), 1))
		}
		return strings.Compare(a.Courier+"/"+a.Service, b.Courier+"/"+b.Service)
	})
	return out, nil
}

type courierGroup struct {
	couriers   []string
	rule       WeightRule
	configured bool
}

func (q *ShippingQuoter) groups(couriers []string) []courierGroup {
	if len(couriers) == 0 {
		r, ok := q.Weights.For("")
		return []courierGroup{{rule: r, configured: ok}}
	}
	var gs []courierGroup
	for _, c := range couriers {
		c = strings.ToLower(strings.TrimSpace(c))
		r, ok := q.Weights.For(c)
		i := slices.IndexFunc(gs, func(g courierGroup) bool { return g.rule == r && g.configured == ok })
		if i < 0 {
			gs = append(gs, courierGroup{rule: r, configured: ok})
			i = len(gs) - 1
		}
		if !slices.Contains(gs[i].couriers, c) {
			gs[i].couriers = append(gs[i].couriers, c)
		}
	}
	return gs
}

func (q *ShippingQuoter) quoteGroup(ctx context.Context, req RateRequest, rule WeightRule, configured bool) ([]Rate, error) {
	in := RateInputs{OriginAreaID: req.Origin.AreaID, DestinationAreaID: req.Destination.AreaID,
		OriginPostalCode: req.Origin.PostalCode, DestinationPostalCode: req.Destination.PostalCode,
		ActualGrams: req.Parcel.WeightGrams, ChargeableGrams: req.Parcel.WeightGrams, WeightRule: "actual grams",
		WeightRuleSource: "none"}
	if configured {
		in.VolumetricGrams = rule.VolumetricGrams(req.Parcel)
		in.ChargeableGrams = rule.Chargeable(req.Parcel)
		in.WeightRule, in.WeightRuleSource = rule.String(), "config"
	}
	req.Parcel.WeightGrams = in.ChargeableGrams
	key := rateCacheKey(q.Provider.Name(), req)
	now := q.now()
	if rates, ok := q.cached(key, now); ok {
		return rates, nil
	}
	in.Provider = q.Provider.Name()
	rates, err := q.call(ctx, q.Provider, req)
	if err != nil && q.Fallback != nil {
		var re *RateError
		if errors.As(err, &re) && re.Kind != RateRejected {
			in.Provider = q.Fallback.Name()
			rates, err = q.call(ctx, q.Fallback, req)
		}
	}
	if err != nil {
		return nil, err
	}
	ttl := q.QuoteTTL
	if ttl <= 0 {
		ttl = DefaultQuoteTTL
	}
	for i := range rates {
		r := &rates[i]
		id, err := q.newQuoteID()
		if err != nil {
			return nil, err
		}
		pin := in
		if r.Inputs.WeightRuleSource == "provider" { // the provider reported its own rounding
			pin.ChargeableGrams, pin.WeightRule, pin.WeightRuleSource = r.Inputs.ChargeableGrams, r.Inputs.WeightRule, "provider"
		}
		r.QuoteID, r.Provider, r.QuotedAt, r.ExpiresAt, r.Inputs = id, in.Provider, now, now.Add(ttl), pin
	}
	if err := q.Quotes.SaveQuotes(ctx, rates); err != nil {
		return nil, err
	}
	q.store(key, rates, now, ttl)
	return slices.Clone(rates), nil
}

// call runs one provider under the timeout and validates what it returned.
func (q *ShippingQuoter) call(ctx context.Context, p RateProvider, req RateRequest) ([]Rate, error) {
	timeout := q.Timeout
	if timeout <= 0 {
		timeout = DefaultShippingTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	rates, err := p.Rates(cctx, req)
	if err != nil {
		if cctx.Err() != nil && ctx.Err() == nil {
			err = context.DeadlineExceeded
		}
		return nil, rateErrorOf(p.Name(), err)
	}
	var kept []Rate
	for _, r := range rates {
		r.Courier = strings.ToLower(strings.TrimSpace(r.Courier))
		if r.Courier == "" || strings.TrimSpace(r.Service) == "" || r.Price.Minor < 0 || r.Price.Validate() != nil {
			return nil, &RateError{Provider: p.Name(), Kind: RateInvalidResponse,
				Message: fmt.Sprintf("rate %q/%q has no courier, service or valid integer price", r.Courier, r.Service)}
		}
		if len(req.Couriers) == 0 || slices.Contains(req.Couriers, r.Courier) {
			kept = append(kept, r)
		}
	}
	if len(kept) == 0 {
		return nil, &RateError{Provider: p.Name(), Kind: RateNoRates, Message: "no courier service quoted this route"}
	}
	return kept, nil
}

func (q *ShippingQuoter) cached(key string, now time.Time) ([]Rate, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, ok := q.cache[key]
	if !ok || !now.Before(e.until) {
		delete(q.cache, key)
		return nil, false
	}
	return slices.Clone(e.rates), true
}

func (q *ShippingQuoter) store(key string, rates []Rate, now time.Time, ttl time.Duration) {
	cttl := q.CacheTTL
	if cttl == 0 {
		cttl = DefaultRateCacheTTL
	}
	if cttl < 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.cache == nil {
		q.cache = map[string]cachedRates{}
	}
	for k, e := range q.cache {
		if !now.Before(e.until) {
			delete(q.cache, k)
		}
	}
	q.cache[key] = cachedRates{rates: slices.Clone(rates), until: now.Add(min(cttl, ttl))}
}

func rateCacheKey(provider string, req RateRequest) string {
	p := req.Parcel
	return strings.Join([]string{provider, req.Origin.AreaID, req.Origin.PostalCode, req.Destination.AreaID,
		req.Destination.PostalCode, strconv.FormatInt(p.WeightGrams, 10), strconv.FormatInt(p.LengthMM, 10),
		strconv.FormatInt(p.WidthMM, 10), strconv.FormatInt(p.HeightMM, 10), p.Value.String(),
		strings.Join(req.Couriers, ",")}, "\x1f")
}

func (q *ShippingQuoter) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *ShippingQuoter) newQuoteID() (string, error) {
	if q.NewQuoteID != nil {
		return q.NewQuoteID()
	}
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "SHQ-" + hex.EncodeToString(b), nil
}

// FixedRate is one row of a store's own shipping table. The price is Base
// for the first StepGrams (default 1000) of chargeable weight plus PerStep
// for each further started step; a zero PerStep is a flat rate.
// PostalPrefixes limits the row to destination postal codes with one of the
// prefixes; empty serves every destination.
type FixedRate struct {
	Courier        string   `json:"courier"`
	Service        string   `json:"service"`
	Name           string   `json:"name,omitempty"`
	Base           Amount   `json:"base"`
	PerStep        Amount   `json:"per_step,omitzero"`
	StepGrams      int64    `json:"step_grams,omitempty"`
	ETA            ETA      `json:"eta,omitzero"`
	PostalPrefixes []string `json:"postal_prefixes,omitempty"`
}

// FixedRateProvider quotes from the store's configured table (a manual,
// flat-rate store). It is a quote, not an assumption: a route with no row
// returns RateNoRates.
type FixedRateProvider struct {
	ProviderName string
	Table        []FixedRate
}

// Name returns ProviderName or "fixed".
func (p FixedRateProvider) Name() string {
	if p.ProviderName != "" {
		return p.ProviderName
	}
	return "fixed"
}

// Rates prices every row that serves the destination.
func (p FixedRateProvider) Rates(_ context.Context, req RateRequest) ([]Rate, error) {
	var out []Rate
	for _, row := range p.Table {
		if len(row.PostalPrefixes) > 0 && !slices.ContainsFunc(row.PostalPrefixes, func(pre string) bool {
			return pre != "" && strings.HasPrefix(req.Destination.PostalCode, pre)
		}) {
			continue
		}
		step := row.StepGrams
		if step <= 0 {
			step = 1000
		}
		steps := max((req.Parcel.WeightGrams+step-1)/step, 1)
		extra, err := mulInt(row.PerStep.Minor, steps-1)
		if err == nil {
			extra, err = addInt(row.Base.Minor, extra)
		}
		if err != nil || row.Base.Validate() != nil || row.PerStep.Minor != 0 && row.PerStep.Currency != row.Base.Currency {
			return nil, &RateError{Provider: p.Name(), Kind: RateInvalidResponse,
				Message: fmt.Sprintf("fixed rate %s/%s is misconfigured", row.Courier, row.Service)}
		}
		out = append(out, Rate{Courier: row.Courier, CourierName: row.Name, Service: row.Service,
			ServiceName: row.Name, Price: NewAmount(extra, row.Base.Currency), ETA: row.ETA})
	}
	return out, nil
}
