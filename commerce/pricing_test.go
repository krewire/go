package commerce_test

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

var t0 = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

func testCatalog() commerce.Catalog {
	kaos := physical()
	kaos.Variants = []commerce.Variant{
		{ID: "s", Name: "S", Stock: 0, TrackStock: true},
		{ID: "xl", Name: "XL", Price: commerce.IDR(120000), Stock: 3, TrackStock: true},
		{ID: "m", Name: "M"}, // falls back to the product price, untracked stock
	}
	kaos.Bumps = []commerce.OrderBump{{ID: "wrap", Name: "Gift wrap", Price: commerce.IDR(15000)}}
	eb := digital()
	eb.Bumps = []commerce.OrderBump{{ID: "course", Name: "Video course", Price: commerce.IDR(99000), ProductID: "course"}}
	return commerce.Catalog{"kaos": kaos, "ebook": eb}
}

func coupon(code string, mod func(*commerce.Coupon)) commerce.CouponState {
	c := commerce.Coupon{Code: code, Kind: commerce.CouponPercent, PercentBPS: 1000}
	if mod != nil {
		mod(&c)
	}
	return commerce.CouponState{Coupon: c}
}

func price(t *testing.T, cart commerce.Cart, coupons ...commerce.CouponState) commerce.PricedCart {
	t.Helper()
	pc, err := commerce.PriceCart(cart, testCatalog(), coupons, t0)
	if err != nil {
		t.Fatal(err)
	}
	return pc
}

func TestPriceCartVariantsAndStock(t *testing.T) {
	pc := price(t, commerce.Cart{Lines: []commerce.CartLine{
		{ProductID: "kaos", VariantID: "xl", Quantity: 2},
		{ProductID: "kaos", VariantID: "m", Quantity: 1},
		{ProductID: "kaos", VariantID: "s", Quantity: 1},
		{ProductID: "kaos", VariantID: "xl", Quantity: 2}, // 4 > 3 in stock
		{ProductID: "kaos", Quantity: 1},
		{ProductID: "nope", Quantity: 1},
	}, Bumps: []string{"wrap", "course", "wrap"}})
	if pc.Lines[0].UnitPrice != commerce.IDR(120000) || pc.Lines[0].PriceSource != "variant" {
		t.Errorf("variant price must override product price: %+v", pc.Lines[0])
	}
	if pc.Lines[1].UnitPrice != commerce.IDR(100000) || pc.Lines[1].PriceSource != "product" {
		t.Errorf("variant without price falls back to product: %+v", pc.Lines[1])
	}
	var codes []string
	for _, r := range pc.Rejections {
		codes = append(codes, r.ProductID+r.BumpID+"/"+r.VariantID+"="+r.Code)
	}
	want := []string{"kaos/s=out_of_stock", "kaos/xl=out_of_stock", "kaos/=unknown_variant", "nope/=unknown_product",
		"course/=unknown_bump", "wrap/=duplicate"}
	if !slices.Equal(codes, want) {
		t.Errorf("rejections %v, want %v", codes, want)
	}
	if !errors.Is(pc.Err(), commerce.ErrValidation) {
		t.Error("rejections must surface through Err")
	}
	if pc.ItemsTotal.Minor != 340000 || pc.BumpsTotal.Minor != 15000 || pc.Total.Minor != 355000 {
		t.Errorf("totals %+v", pc)
	}
	if !pc.RequiresShipping || pc.WeightGrams != 750 {
		t.Errorf("shipping %v weight %d", pc.RequiresShipping, pc.WeightGrams)
	}
}

func TestPriceCartDigitalNeedsNoShipping(t *testing.T) {
	pc := price(t, commerce.Cart{Lines: []commerce.CartLine{{ProductID: "ebook", Quantity: 1}}, Bumps: []string{"course"}})
	if pc.RequiresShipping || pc.Err() != nil || pc.Total.Minor != 149000 {
		t.Errorf("%+v err=%v", pc, pc.Err())
	}
	if slices.Contains(commerce.RequiredBuyerFields(pc.Kinds...), commerce.BuyerAddress) {
		t.Error("digital cart requires an address")
	}
}

func TestPriceCartCoupons(t *testing.T) {
	one := commerce.Cart{Lines: []commerce.CartLine{{ProductID: "kaos", VariantID: "m", Quantity: 1}}} // 100000
	cases := []struct {
		name     string
		cart     func(*commerce.Cart)
		coupon   commerce.CouponState
		reason   commerce.CouponReason
		discount int64
	}{
		{"percent", nil, coupon("P10", nil), commerce.CouponApplied, 10000},
		{"code is case-insensitive", func(c *commerce.Cart) { c.CouponCodes = []string{" p10 "} }, coupon("P10", nil),
			commerce.CouponApplied, 10000},
		{"expired", nil, coupon("P10", func(c *commerce.Coupon) { c.EndsAt = t0 }), commerce.CouponExpired, 0},
		{"not yet valid", nil, coupon("P10", func(c *commerce.Coupon) { c.StartsAt = t0.Add(time.Second) }),
			commerce.CouponNotYetValid, 0},
		{"inside window", nil, coupon("P10", func(c *commerce.Coupon) {
			c.StartsAt, c.EndsAt = t0, t0.Add(time.Hour)
		}), commerce.CouponApplied, 10000},
		{"total limit", nil, func() commerce.CouponState {
			s := coupon("P10", func(c *commerce.Coupon) { c.MaxUses = 5 })
			s.Used = 5
			return s
		}(), commerce.CouponUsageLimit, 0},
		{"per-customer limit", func(c *commerce.Cart) { c.CustomerKey = "+628123" }, func() commerce.CouponState {
			s := coupon("P10", func(c *commerce.Coupon) { c.MaxUsesPerCustomer = 1 })
			s.UsedByCustomer = map[string]int64{"+628123": 1}
			return s
		}(), commerce.CouponCustomerLimit, 0},
		{"per-customer limit other customer", func(c *commerce.Cart) { c.CustomerKey = "+628999" },
			func() commerce.CouponState {
				s := coupon("P10", func(c *commerce.Coupon) { c.MaxUsesPerCustomer = 1 })
				s.UsedByCustomer = map[string]int64{"+628123": 1}
				return s
			}(), commerce.CouponApplied, 10000},
		{"per-customer limit needs identity", nil, coupon("P10", func(c *commerce.Coupon) { c.MaxUsesPerCustomer = 1 }),
			commerce.CouponCustomerRequired, 0},
		{"min order", nil, coupon("P10", func(c *commerce.Coupon) { c.MinOrder = commerce.IDR(100001) }),
			commerce.CouponMinOrder, 0},
		{"min order met", nil, coupon("P10", func(c *commerce.Coupon) { c.MinOrder = commerce.IDR(100000) }),
			commerce.CouponApplied, 10000},
		{"out of scope", nil, coupon("P10", func(c *commerce.Coupon) { c.ProductIDs = []string{"ebook"} }),
			commerce.CouponOutOfScope, 0},
		{"scope limits the base", func(c *commerce.Cart) {
			c.Lines = append(c.Lines, commerce.CartLine{ProductID: "ebook", Quantity: 1})
		}, coupon("P10", func(c *commerce.Coupon) { c.ProductIDs = []string{"ebook"} }), commerce.CouponApplied, 5000},
		{"percent capped at subtotal", nil, coupon("P100", func(c *commerce.Coupon) { c.PercentBPS = 10000 }),
			commerce.CouponApplied, 100000},
		{"fixed never negative", nil, coupon("F", func(c *commerce.Coupon) {
			c.Kind, c.PercentBPS, c.Amount = commerce.CouponFixed, 0, commerce.IDR(250000)
		}), commerce.CouponApplied, 100000},
		{"fixed currency", nil, coupon("F", func(c *commerce.Coupon) {
			c.Kind, c.PercentBPS, c.Amount = commerce.CouponFixed, 0, commerce.NewAmount(500, "USD")
		}), commerce.CouponCurrency, 0},
		{"unknown", func(c *commerce.Cart) { c.CouponCodes = []string{"NOPE"} }, coupon("P10", nil), commerce.CouponUnknown, 0},
		{"misconfigured", nil, coupon("P10", func(c *commerce.Coupon) { c.PercentBPS = 0 }), commerce.CouponInvalid, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cart := one
			cart.Lines = slices.Clone(one.Lines)
			cart.CouponCodes = []string{c.coupon.Coupon.Code}
			if c.cart != nil {
				c.cart(&cart)
			}
			pc := price(t, cart, c.coupon)
			if len(pc.Coupons) != 1 || pc.Coupons[0].Reason != c.reason || pc.Discount.Minor != c.discount {
				t.Fatalf("coupons %+v discount %d, want %s/%d", pc.Coupons, pc.Discount.Minor, c.reason, c.discount)
			}
			if pc.Coupons[0].Message == "" || pc.Total.Minor != pc.Subtotal.Minor-c.discount || pc.Total.Minor < 0 {
				t.Errorf("explanation/total: %+v", pc)
			}
		})
	}
}

func TestPriceCartOneCouponApplies(t *testing.T) {
	cart := commerce.Cart{Lines: []commerce.CartLine{{ProductID: "ebook", Quantity: 1}},
		CouponCodes: []string{"BAD", "P10", "F5", "P10"}}
	pc := price(t, cart, coupon("P10", nil), coupon("F5", func(c *commerce.Coupon) {
		c.Kind, c.PercentBPS, c.Amount = commerce.CouponFixed, 0, commerce.IDR(5000)
	}))
	var got []commerce.CouponReason
	for _, c := range pc.Coupons {
		got = append(got, c.Reason)
	}
	want := []commerce.CouponReason{commerce.CouponUnknown, commerce.CouponApplied, commerce.CouponNotCombinable,
		commerce.CouponDuplicate}
	if !slices.Equal(got, want) || pc.AppliedCoupon() != "P10" || pc.Discount.Minor != 5000 {
		t.Errorf("got %v applied %q discount %d", got, pc.AppliedCoupon(), pc.Discount.Minor)
	}
	ex := strings.Join(pc.Explain(), "\n")
	for _, s := range []string{"coupon P10 applied", "coupon F5 rejected", "not_combinable", "total 45000 IDR"} {
		if !strings.Contains(ex, s) {
			t.Errorf("explanation lacks %q:\n%s", s, ex)
		}
	}
}

func TestPriceCartIgnoresClientPrices(t *testing.T) {
	honest := commerce.Cart{Lines: []commerce.CartLine{{ProductID: "kaos", VariantID: "xl", Quantity: 1}}}
	tampered := commerce.Cart{Lines: []commerce.CartLine{{ProductID: "kaos", VariantID: "xl", Quantity: 1,
		ClientUnitPrice: commerce.IDR(1)}}, ClientTotal: commerce.IDR(1)}
	a, b := price(t, honest), price(t, tampered)
	if !reflect.DeepEqual(a, b) || a.Total.Minor != 120000 {
		t.Errorf("tampered client price changed pricing: %+v vs %+v", a, b)
	}
}

func TestPriceCartOverflow(t *testing.T) {
	cat := commerce.Catalog{"big": {ID: "big", Name: "Big", Kind: commerce.ProductDigital,
		Price: commerce.IDR(math.MaxInt64 / 2)}}
	_, err := commerce.PriceCart(commerce.Cart{Lines: []commerce.CartLine{{ProductID: "big", Quantity: 3}}}, cat, nil, t0)
	var fe *commerce.FeeError
	if !errors.As(err, &fe) || fe.Code != commerce.FeeOverflow {
		t.Errorf("want overflow error, got %v", err)
	}
}

// TestPriceCartProperties checks determinism and the total invariants over
// random carts and coupons.
func TestPriceCartProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	ids := []string{"kaos", "ebook", "nope"}
	variants := []string{"", "s", "m", "xl"}
	for i := range 2000 {
		var cart commerce.Cart
		for range r.IntN(5) {
			cart.Lines = append(cart.Lines, commerce.CartLine{ProductID: ids[r.IntN(3)], VariantID: variants[r.IntN(4)],
				Quantity: int64(r.IntN(6)), ClientUnitPrice: commerce.IDR(r.Int64N(1000))})
		}
		if r.IntN(2) == 0 {
			cart.Bumps = []string{"wrap", "course"}[:r.IntN(3)]
		}
		coupons := []commerce.CouponState{
			coupon("P", func(c *commerce.Coupon) { c.PercentBPS = 1 + r.Int64N(10000) }),
			coupon("F", func(c *commerce.Coupon) {
				c.Kind, c.PercentBPS, c.Amount = commerce.CouponFixed, 0, commerce.IDR(1+r.Int64N(500000))
			}),
		}
		cart.CouponCodes = []string{"P", "F"}[r.IntN(2):][:1]
		a, err := commerce.PriceCart(cart, testCatalog(), coupons, t0)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := commerce.PriceCart(cart, testCatalog(), coupons, t0)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("case %d: not deterministic", i)
		}
		var sum int64
		for _, l := range a.Lines {
			sum += l.Total.Minor
			if l.Total.Minor != l.UnitPrice.Minor*l.Quantity {
				t.Fatalf("case %d: line %+v", i, l)
			}
		}
		if sum != a.Subtotal.Minor || a.Subtotal.Minor != a.ItemsTotal.Minor+a.BumpsTotal.Minor ||
			a.Discount.Minor < 0 || a.Discount.Minor > a.Subtotal.Minor ||
			a.Total.Minor != a.Subtotal.Minor-a.Discount.Minor {
			t.Fatalf("case %d: invariant broken: %+v", i, a)
		}
	}
}
