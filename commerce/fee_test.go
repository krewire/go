package commerce_test

import (
	"errors"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/krewire/krewire/commerce"
)

var (
	customerPays = commerce.BearerSelection{StoreDefault: commerce.FeeBearerCustomer}
	merchantPays = commerce.BearerSelection{StoreDefault: commerce.FeeBearerMerchant}
)

func qris() commerce.FeeSchedule {
	return commerce.FeeSchedule{Channel: "qris", Version: "test-1", PercentBPS: 70, VATBPS: 1100,
		Rounding: commerce.RoundHalfUp}
}

func feeCode(err error) commerce.FeeErrorCode {
	var fe *commerce.FeeError
	if errors.As(err, &fe) {
		return fe.Code
	}
	return ""
}

func mustQuote(t *testing.T, sub int64, bearer commerce.BearerSelection, s commerce.FeeSchedule) commerce.Breakdown {
	t.Helper()
	b, err := commerce.Quote(commerce.IDR(sub), s.Channel, bearer, s)
	if err != nil {
		t.Fatalf("Quote(%d): %v", sub, err)
	}
	return b
}

// TestQuoteWorkedExamples pins the IDR examples in docs/modules/commerce.md.
func TestQuoteWorkedExamples(t *testing.T) {
	va := commerce.FeeSchedule{Channel: "va", Version: "test-1", Fixed: commerce.IDR(4000), VATBPS: 1100,
		Rounding: commerce.RoundHalfUp}
	cases := []struct {
		name                      string
		s                         commerce.FeeSchedule
		bearer                    commerce.BearerSelection
		fee, vat, total, merchant int64
	}{
		{"qris merchant", qris(), merchantPays, 700, 77, 100000, 99223},
		{"qris customer", qris(), customerPays, 705, 78, 100783, 100000},
		{"va merchant", va, merchantPays, 4000, 440, 100000, 95560},
		{"va customer", va, customerPays, 4000, 440, 104440, 100000},
	}
	for _, c := range cases {
		b := mustQuote(t, 100000, c.bearer, c.s)
		got := [4]int64{b.Fee.Minor, b.FeeVAT.Minor, b.CustomerTotal.Minor, b.MerchantNet.Minor}
		if got != [4]int64{c.fee, c.vat, c.total, c.merchant} {
			t.Errorf("%s: fee/vat/total/net = %v", c.name, got)
		}
		if b.ScheduleVersion != "test-1" || b.BearerRule != commerce.BearerRuleStoreDefault || len(b.Lines) != 5 {
			t.Errorf("%s: audit fields = %q %q %d lines", c.name, b.ScheduleVersion, b.BearerRule, len(b.Lines))
		}
	}
}

func TestQuoteInvariantsProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(836))
	modes := []commerce.RoundingMode{commerce.RoundHalfUp, commerce.RoundHalfEven, commerce.RoundDown, commerce.RoundUp}
	for i := range 8000 {
		s := commerce.FeeSchedule{Channel: "c", PercentBPS: rng.Int63n(1000), VATBPS: rng.Int63n(2000),
			Fixed: commerce.IDR(rng.Int63n(5000)), Rounding: modes[rng.Intn(len(modes))]}
		if i%3 == 0 {
			s.Min, s.Max = commerce.IDR(rng.Int63n(3000)), commerce.IDR(3000+rng.Int63n(20000))
		}
		sub := 1 + rng.Int63n(1_000_000_000)
		if i%5 == 0 {
			sub = 1 + rng.Int63n(1<<50)
		}
		for _, bearer := range []commerce.BearerSelection{merchantPays, customerPays} {
			b, err := commerce.Quote(commerce.IDR(sub), "c", bearer, s)
			if feeCode(err) == commerce.FeeExceedsSubtotal {
				continue
			}
			if err != nil {
				t.Fatalf("%+v %d: %v", s, sub, err)
			}
			if b.CustomerTotal.Minor-b.Fee.Minor-b.FeeVAT.Minor != b.MerchantNet.Minor {
				t.Fatalf("invariant broken: %+v", b)
			}
			if bearer == merchantPays && b.CustomerTotal.Minor != sub {
				t.Fatalf("merchant bearer changed the customer total: %+v", b)
			}
			if bearer == customerPays {
				if b.MerchantNet.Minor != sub {
					t.Fatalf("customer bearer: merchant net %d != subtotal %d", b.MerchantNet.Minor, sub)
				}
				// Minimality: one rupiah less must not already pay out the subtotal.
				prev, err := commerce.Quote(commerce.IDR(b.CustomerTotal.Minor-1), "c", merchantPays, s)
				if err == nil && b.CustomerTotal.Minor > sub && prev.MerchantNet.Minor == sub {
					t.Fatalf("gross-up not minimal for %d: %d", sub, b.CustomerTotal.Minor)
				}
			}
		}
	}
}

func TestQuoteRoundingBoundaries(t *testing.T) {
	// 1% of 149 / 150 / 151 / 250 = 1.49 / 1.5 / 1.51 / 2.5 rupiah.
	cases := []struct {
		mode commerce.RoundingMode
		want [4]int64
	}{
		{commerce.RoundHalfUp, [4]int64{1, 2, 2, 3}},
		{commerce.RoundHalfEven, [4]int64{1, 2, 2, 2}},
		{commerce.RoundDown, [4]int64{1, 1, 1, 2}},
		{commerce.RoundUp, [4]int64{2, 2, 2, 3}},
	}
	for _, c := range cases {
		s := commerce.FeeSchedule{Channel: "c", PercentBPS: 100, Rounding: c.mode}
		var got [4]int64
		for i, sub := range []int64{149, 150, 151, 250} {
			got[i] = mustQuote(t, sub, merchantPays, s).Fee.Minor
		}
		if got != c.want {
			t.Errorf("%s: fees = %v, want %v", c.mode, got, c.want)
		}
	}
	// VAT rounds with the same mode: 11% of fee 5 = 0.55.
	s := commerce.FeeSchedule{Channel: "c", Fixed: commerce.IDR(5), VATBPS: 1100, Rounding: commerce.RoundDown}
	if v := mustQuote(t, 1000, merchantPays, s).FeeVAT.Minor; v != 0 {
		t.Errorf("down VAT = %d", v)
	}
	s.Rounding = commerce.RoundHalfUp
	if v := mustQuote(t, 1000, merchantPays, s).FeeVAT.Minor; v != 1 {
		t.Errorf("half-up VAT = %d", v)
	}
	s.Rounding = commerce.RoundExact
	if _, err := commerce.Quote(commerce.IDR(1000), "c", merchantPays, s); feeCode(err) != commerce.FeeInexact {
		t.Errorf("exact mode with a fractional VAT: %v", err)
	}
}

func TestQuoteMinMax(t *testing.T) {
	s := commerce.FeeSchedule{Channel: "c", PercentBPS: 200, Min: commerce.IDR(1000), Max: commerce.IDR(5000),
		Rounding: commerce.RoundHalfUp}
	for sub, want := range map[int64]int64{10000: 1000, 100000: 2000, 1000000: 5000} {
		if f := mustQuote(t, sub, merchantPays, s).Fee.Minor; f != want {
			t.Errorf("fee(%d) = %d, want %d", sub, f, want)
		}
	}
	if b := mustQuote(t, 1000000, customerPays, s); b.CustomerTotal.Minor != 1005000 {
		t.Errorf("capped gross-up = %d", b.CustomerTotal.Minor)
	}
}

func TestQuoteErrors(t *testing.T) {
	cases := []struct {
		name   string
		sub    commerce.Amount
		bearer commerce.BearerSelection
		s      commerce.FeeSchedule
		want   commerce.FeeErrorCode
	}{
		{"rate too high", commerce.IDR(1000), customerPays,
			commerce.FeeSchedule{Channel: "c", PercentBPS: 9100, VATBPS: 1100, Rounding: commerce.RoundUp}, commerce.FeeNoGrossUp},
		{"overflow", commerce.IDR(math.MaxInt64), customerPays, qris(), commerce.FeeOverflow},
		{"fixed overflow", commerce.IDR(10), merchantPays,
			commerce.FeeSchedule{Channel: "c", PercentBPS: 100, Fixed: commerce.IDR(math.MaxInt64), Rounding: commerce.RoundUp}, commerce.FeeOverflow},
		{"fee above subtotal", commerce.IDR(1000), merchantPays,
			commerce.FeeSchedule{Channel: "c", Fixed: commerce.IDR(4000), Rounding: commerce.RoundUp}, commerce.FeeExceedsSubtotal},
		{"no rounding", commerce.IDR(1000), merchantPays, commerce.FeeSchedule{Channel: "c"}, commerce.FeeInvalidSchedule},
		{"rate above 100%", commerce.IDR(1000), merchantPays,
			commerce.FeeSchedule{Channel: "c", PercentBPS: 10001, Rounding: commerce.RoundUp}, commerce.FeeInvalidSchedule},
		{"min above max", commerce.IDR(1000), merchantPays, commerce.FeeSchedule{Channel: "c", Rounding: commerce.RoundUp,
			Min: commerce.IDR(10), Max: commerce.IDR(5)}, commerce.FeeInvalidSchedule},
		{"currency", commerce.NewAmount(1000, "USD"), merchantPays, commerce.FeeSchedule{Channel: "c",
			Fixed: commerce.IDR(1), Rounding: commerce.RoundUp}, commerce.FeeInvalidSchedule},
		{"zero subtotal", commerce.IDR(0), merchantPays, qris(), commerce.FeeInvalidInput},
		{"bearer unset", commerce.IDR(1000), commerce.BearerSelection{}, qris(), commerce.FeeBearerUnset},
		{"bad bearer", commerce.IDR(1000), commerce.BearerSelection{Checkout: "platform"}, qris(), commerce.FeeInvalidInput},
	}
	for _, c := range cases {
		ch := c.s.Channel
		if _, err := commerce.Quote(c.sub, ch, c.bearer, c.s); feeCode(err) != c.want {
			t.Errorf("%s: err = %v, want %s", c.name, err, c.want)
		}
	}
	if _, err := commerce.Quote(commerce.IDR(1000), "va", merchantPays, qris()); feeCode(err) != commerce.FeeChannelMismatch {
		t.Errorf("channel mismatch: %v", err)
	}
}

func TestBearerPrecedence(t *testing.T) {
	m, c := commerce.FeeBearerMerchant, commerce.FeeBearerCustomer
	cases := []struct {
		sel  commerce.BearerSelection
		want commerce.FeeBearer
		rule commerce.BearerRule
	}{
		{commerce.BearerSelection{Product: c, Checkout: m, StoreDefault: m}, c, commerce.BearerRuleProduct},
		{commerce.BearerSelection{Checkout: c, StoreDefault: m}, c, commerce.BearerRuleCheckout},
		{commerce.BearerSelection{Checkout: m, StoreDefault: c}, m, commerce.BearerRuleCheckout},
		{commerce.BearerSelection{StoreDefault: c}, c, commerce.BearerRuleStoreDefault},
	}
	for _, tc := range cases {
		b, err := commerce.Quote(commerce.IDR(50000), "qris", tc.sel, qris())
		if err != nil || b.Bearer != tc.want || b.BearerRule != tc.rule {
			t.Errorf("%+v: got %s via %s (%v), want %s via %s", tc.sel, b.Bearer, b.BearerRule, err, tc.want, tc.rule)
		}
	}
}

func TestLoadFeeSchedules(t *testing.T) {
	cfg := `[{"channel":"qris","version":"2026-12","percent_bps":70,"vat_bps":1100,"rounding":"half-up"},
	 {"channel":"va_bca","version":"2026-12","fixed":{"minor":4000,"currency":"IDR"},"vat_bps":1100,"rounding":"up"}]`
	table, err := commerce.LoadFeeSchedules(strings.NewReader(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if b := mustQuote(t, 100000, merchantPays, table["qris"]); b.MerchantNet.Minor != 99223 || b.ScheduleVersion != "2026-12" {
		t.Errorf("qris from config: %+v", b)
	}
	for _, bad := range []string{
		`[{"channel":"qris","percent_bps":70}]`,
		`[{"channel":"qris","rounding":"nearest"}]`,
		`[{"percent_bps":70,"rounding":"up"}]`,
		`[{"channel":"a","rounding":"up"},{"channel":"a","rounding":"up"}]`,
		`[{"channel":"a","rounding":"up","rate":0.7}]`,
	} {
		if _, err := commerce.LoadFeeSchedules(strings.NewReader(bad)); feeCode(err) != commerce.FeeInvalidSchedule {
			t.Errorf("%s: err = %v", bad, err)
		}
	}
}
