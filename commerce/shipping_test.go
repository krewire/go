package commerce_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

func TestWeightRuleBoundaries(t *testing.T) {
	jne := commerce.WeightRule{StepGrams: 1000, ToleranceGrams: 300, MinGrams: 1000}
	half := commerce.WeightRule{StepGrams: 500}
	vol := commerce.WeightRule{StepGrams: 1000, VolumetricDivisor: 6000}
	cases := []struct {
		rule commerce.WeightRule
		p    commerce.Parcel
		want int64
	}{
		{jne, commerce.Parcel{WeightGrams: 1}, 1000},
		{jne, commerce.Parcel{WeightGrams: 1000}, 1000},
		{jne, commerce.Parcel{WeightGrams: 1300}, 1000},
		{jne, commerce.Parcel{WeightGrams: 1301}, 2000},
		{jne, commerce.Parcel{WeightGrams: 2300}, 2000},
		{jne, commerce.Parcel{WeightGrams: 2301}, 3000},
		{half, commerce.Parcel{WeightGrams: 1}, 500},
		{half, commerce.Parcel{WeightGrams: 500}, 500},
		{half, commerce.Parcel{WeightGrams: 501}, 1000},
		// 300×200×100 mm = 6,000,000 mm³ / 6000 = 1000 g volumetric.
		{vol, commerce.Parcel{WeightGrams: 400, LengthMM: 300, WidthMM: 200, HeightMM: 100}, 1000},
		{vol, commerce.Parcel{WeightGrams: 400, LengthMM: 301, WidthMM: 200, HeightMM: 100}, 2000},
		{vol, commerce.Parcel{WeightGrams: 1500, LengthMM: 300, WidthMM: 200, HeightMM: 100}, 2000},
		{vol, commerce.Parcel{WeightGrams: 400, LengthMM: 300, WidthMM: 200}, 1000}, // unknown height: actual
	}
	for _, c := range cases {
		if got := c.rule.Chargeable(c.p); got != c.want {
			t.Errorf("%s %+v: got %d, want %d", c.rule, c.p, got, c.want)
		}
	}
	for _, bad := range []commerce.WeightRule{{}, {StepGrams: 1000, ToleranceGrams: 1000}, {StepGrams: 1, MinGrams: -1},
		{StepGrams: 1, VolumetricDivisor: -1}} {
		if bad.Validate() == nil {
			t.Errorf("%+v: want validation error", bad)
		}
	}
}

func TestParseETA(t *testing.T) {
	cases := []struct {
		text, unit string
		want       commerce.ETA
	}{
		{"2 - 3", "days", commerce.ETA{Min: 2, Max: 3, Unit: "days", Text: "2 - 3"}},
		{"1-2 HARI", "", commerce.ETA{Min: 1, Max: 2, Unit: "days", Text: "1-2 HARI"}},
		{"3 days", "", commerce.ETA{Min: 3, Max: 3, Unit: "days", Text: "3 days"}},
		{"6 jam", "", commerce.ETA{Min: 6, Max: 6, Unit: "hours", Text: "6 jam"}},
		{"1 - 3", "hours", commerce.ETA{Min: 1, Max: 3, Unit: "hours", Text: "1 - 3"}},
		{"", "", commerce.ETA{Unit: "days"}},
		{"soon", "", commerce.ETA{Unit: "days", Text: "soon"}},
	}
	for _, c := range cases {
		if got := commerce.ParseETA(c.text, c.unit); got != c.want {
			t.Errorf("%q/%q: got %+v, want %+v", c.text, c.unit, got, c.want)
		}
	}
}

// shipClock is a settable clock for quoter tests.
type shipClock struct{ now time.Time }

func (c *shipClock) Now() time.Time { return c.now }

func newQuoter(p commerce.RateProvider) (*commerce.ShippingQuoter, *shipClock) {
	clk := &shipClock{now: t0}
	n := 0
	return &commerce.ShippingQuoter{Provider: p, Quotes: &commerce.MemoryQuoteStore{}, Now: clk.Now,
		NewQuoteID: func() (string, error) { n++; return fmt.Sprintf("Q%d", n), nil }}, clk
}

func rateReq(grams int64, couriers ...string) commerce.RateRequest {
	return commerce.RateRequest{Origin: commerce.Address{AreaID: "A-ORIGIN", PostalCode: "12250"},
		Destination: commerce.Address{AreaID: "A-DEST", PostalCode: "40111"},
		Parcel:      commerce.Parcel{WeightGrams: grams}, Couriers: couriers}
}

// perKg quotes 9000 per started kilogram of the weight it is sent.
func perKg(req commerce.RateRequest) ([]commerce.Rate, error) {
	var out []commerce.Rate
	for _, c := range req.Couriers {
		kg := (req.Parcel.WeightGrams + 999) / 1000
		out = append(out, commerce.Rate{Courier: c, Service: "reg", Price: commerce.IDR(9000 * kg),
			ETA: commerce.ETA{Min: 1, Max: 2, Unit: "days"}})
	}
	return out, nil
}

func TestQuoterWeightRulesPerCourier(t *testing.T) {
	fake := &commercetest.ShippingProvider{ProviderName: "fake", Quote: perKg}
	q, _ := newQuoter(fake)
	q.Weights = commerce.WeightRules{ByCourier: map[string]commerce.WeightRule{
		"jne": {StepGrams: 1000, ToleranceGrams: 300}, "sicepat": {StepGrams: 1000}}}
	rates, err := q.Quote(t.Context(), rateReq(1250, "JNE", "sicepat"))
	if err != nil {
		t.Fatal(err)
	}
	reqs := fake.Requests()
	if len(reqs) != 2 || reqs[0].Parcel.WeightGrams != 1000 || reqs[1].Parcel.WeightGrams != 2000 {
		t.Fatalf("each courier group must be sent its own chargeable weight: %+v", reqs)
	}
	if len(rates) != 2 || rates[0].Courier != "jne" || rates[0].Price != commerce.IDR(9000) ||
		rates[1].Price != commerce.IDR(18000) {
		t.Fatalf("rates not sorted by price or wrong: %+v", rates)
	}
	in := rates[1].Inputs
	if in.Provider != "fake" || in.ActualGrams != 1250 || in.ChargeableGrams != 2000 || in.WeightRuleSource != "config" ||
		in.WeightRule != "step=1000g" || in.OriginAreaID != "A-ORIGIN" || in.DestinationAreaID != "A-DEST" ||
		in.DestinationPostalCode != "40111" {
		t.Fatalf("inputs: %+v", in)
	}
	if rates[0].QuoteID == "" || !rates[0].ExpiresAt.Equal(t0.Add(commerce.DefaultQuoteTTL)) {
		t.Fatalf("quote id/expiry: %+v", rates[0])
	}
	if got, err := q.Quotes.GetQuote(t.Context(), rates[1].QuoteID); err != nil || got.Price != rates[1].Price {
		t.Fatalf("quote not stored: %+v %v", got, err)
	}
	// Without a rule the actual grams are sent and the inputs say so.
	q2, _ := newQuoter(&commercetest.ShippingProvider{ProviderName: "fake", Quote: perKg})
	rates, err = q2.Quote(t.Context(), rateReq(1250, "jne"))
	if err != nil || rates[0].Inputs.ChargeableGrams != 1250 || rates[0].Inputs.WeightRuleSource != "none" {
		t.Fatalf("%+v %v", rates, err)
	}
}

// TestRateExplainsInputs is the AI-native criterion: a rate's JSON carries the
// inputs an agent needs to explain a price difference.
func TestRateExplainsInputs(t *testing.T) {
	q, _ := newQuoter(&commercetest.ShippingProvider{ProviderName: "fake", Quote: perKg})
	q.Weights = commerce.WeightRules{Default: &commerce.WeightRule{StepGrams: 1000}}
	rates, err := q.Quote(t.Context(), rateReq(1001, "jne"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rates[0])
	for _, k := range []string{`"actual_grams":1001`, `"chargeable_grams":2000`, `"origin_area_id":"A-ORIGIN"`,
		`"destination_area_id":"A-DEST"`, `"weight_rule_source":"config"`, `"price":{"minor":18000,"currency":"IDR"}`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("rate JSON lacks %s: %s", k, b)
		}
	}
}

func TestQuoterCache(t *testing.T) {
	fake := &commercetest.ShippingProvider{ProviderName: "fake", Quote: perKg}
	q, clk := newQuoter(fake)
	q.CacheTTL = time.Minute
	a, _ := q.Quote(t.Context(), rateReq(500, "jne"))
	clk.now = clk.now.Add(59 * time.Second)
	b, _ := q.Quote(t.Context(), rateReq(500, "jne"))
	if len(fake.Requests()) != 1 || a[0].QuoteID != b[0].QuoteID || !a[0].ExpiresAt.Equal(b[0].ExpiresAt) {
		t.Fatalf("cache must replay the same quote: %+v %+v", a, b)
	}
	clk.now = clk.now.Add(time.Second)
	c, _ := q.Quote(t.Context(), rateReq(500, "jne"))
	if len(fake.Requests()) != 2 || c[0].QuoteID == a[0].QuoteID {
		t.Fatal("expired cache entry must be quoted again")
	}
	if _, _ = q.Quote(t.Context(), rateReq(501, "jne")); len(fake.Requests()) != 3 {
		t.Fatal("another weight must not hit the cache")
	}
	// The cache never outlives the quote.
	q2, clk2 := newQuoter(fake)
	q2.CacheTTL, q2.QuoteTTL = time.Hour, time.Minute
	a, _ = q2.Quote(t.Context(), rateReq(500, "jne"))
	clk2.now = clk2.now.Add(time.Minute)
	if b, _ = q2.Quote(t.Context(), rateReq(500, "jne")); b[0].QuoteID == a[0].QuoteID {
		t.Fatal("cache served an expired quote")
	}
	q2.CacheTTL = -1
	n := len(fake.Requests())
	_, _ = q2.Quote(t.Context(), rateReq(700, "jne"))
	_, _ = q2.Quote(t.Context(), rateReq(700, "jne"))
	if len(fake.Requests()) != n+2 {
		t.Fatal("a negative CacheTTL must disable caching")
	}
}

func TestQuoterFailuresNeverAssumeAPrice(t *testing.T) {
	cases := []struct {
		name string
		p    *commercetest.ShippingProvider
		kind commerce.RateErrorKind
	}{
		{"timeout", &commercetest.ShippingProvider{ProviderName: "slow", Hang: true}, commerce.RateTimeout},
		{"transport", &commercetest.ShippingProvider{ProviderName: "down", Err: errors.New("connection refused")},
			commerce.RateTransport},
		{"rejected", &commercetest.ShippingProvider{ProviderName: "x", Err: &commerce.RateError{Provider: "x",
			Kind: commerce.RateRejected, Message: "bad area"}}, commerce.RateRejected},
		{"no rates", commercetest.NewShippingProvider("empty"), commerce.RateNoRates},
		{"negative price", commercetest.NewShippingProvider("bad", commerce.Rate{Courier: "jne", Service: "reg",
			Price: commerce.IDR(-1)}), commerce.RateInvalidResponse},
		{"no service", commercetest.NewShippingProvider("bad", commerce.Rate{Courier: "jne",
			Price: commerce.IDR(1)}), commerce.RateInvalidResponse},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q, _ := newQuoter(c.p)
			q.Timeout = 20 * time.Millisecond
			rates, err := q.Quote(t.Context(), rateReq(500))
			var re *commerce.RateError
			if rates != nil || !errors.As(err, &re) || re.Kind != c.kind || !errors.Is(err, commerce.ErrShippingUnavailable) ||
				commerce.HTTPStatus(err) != 502 {
				t.Fatalf("want %s RateError and no rates, got %+v %v", c.kind, rates, err)
			}
		})
	}
	if _, err := (&commerce.ShippingQuoter{}).Quote(t.Context(), rateReq(1)); err == nil {
		t.Fatal("missing provider must be a usage error")
	}
	q, _ := newQuoter(commercetest.NewShippingProvider("x"))
	if _, err := q.Quote(t.Context(), commerce.RateRequest{}); !slices.Contains(fieldCodes(t, err), "origin=required") ||
		!slices.Contains(fieldCodes(t, err), "parcel.weight_grams=out_of_range") {
		t.Fatalf("invalid request: %v", err)
	}
}

func TestQuoterExplicitFallback(t *testing.T) {
	flat := commerce.FixedRateProvider{Table: []commerce.FixedRate{{Courier: "kurir-toko", Service: "flat",
		Base: commerce.IDR(15000)}}}
	q, _ := newQuoter(&commercetest.ShippingProvider{ProviderName: "agg", Err: errors.New("dial tcp: i/o timeout")})
	q.Fallback = flat
	rates, err := q.Quote(t.Context(), rateReq(500))
	if err != nil || len(rates) != 1 || rates[0].Provider != "fixed" || rates[0].Inputs.Provider != "fixed" ||
		rates[0].Price != commerce.IDR(15000) {
		t.Fatalf("fallback must quote from the configured table: %+v %v", rates, err)
	}
	q, _ = newQuoter(&commercetest.ShippingProvider{ProviderName: "agg", Err: &commerce.RateError{Provider: "agg",
		Kind: commerce.RateRejected, Message: "unknown area"}})
	q.Fallback = flat
	if _, err := q.Quote(t.Context(), rateReq(500)); !errors.Is(err, commerce.ErrShippingUnavailable) {
		t.Fatal("a rejected request must not fall back")
	}
}

func TestFixedRateProvider(t *testing.T) {
	p := commerce.FixedRateProvider{ProviderName: "toko", Table: []commerce.FixedRate{
		{Courier: "kurir", Service: "kg", Base: commerce.IDR(10000), PerStep: commerce.IDR(5000)},
		{Courier: "kurir", Service: "jabar", Base: commerce.IDR(8000), PostalPrefixes: []string{"40", "41"}},
	}}
	cases := []struct {
		grams int64
		dest  string
		want  []commerce.Amount
	}{
		{1, "40111", []commerce.Amount{commerce.IDR(10000), commerce.IDR(8000)}},
		{1000, "12250", []commerce.Amount{commerce.IDR(10000)}},
		{1001, "12250", []commerce.Amount{commerce.IDR(15000)}},
		{3000, "41000", []commerce.Amount{commerce.IDR(20000), commerce.IDR(8000)}},
	}
	for _, c := range cases {
		req := rateReq(c.grams)
		req.Destination.PostalCode = c.dest
		rates, err := p.Rates(t.Context(), req)
		var got []commerce.Amount
		for _, r := range rates {
			got = append(got, r.Price)
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%d g to %s: got %v %v, want %v", c.grams, c.dest, got, err, c.want)
		}
	}
	bad := commerce.FixedRateProvider{Table: []commerce.FixedRate{{Courier: "k", Service: "s", Base: commerce.IDR(1),
		PerStep: commerce.NewAmount(1, "USD")}}}
	if _, err := bad.Rates(t.Context(), rateReq(2000)); !errors.Is(err, commerce.ErrShippingUnavailable) {
		t.Fatalf("mixed currencies must be refused: %v", err)
	}
}
