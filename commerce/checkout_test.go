package commerce_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

// countingProvider counts CreatePayment calls and can fail them.
type countingProvider struct {
	*commercetest.Provider
	creates atomic.Int64
	fail    atomic.Bool
}

func (p *countingProvider) CreatePayment(ctx context.Context, req commerce.PaymentRequest) (*commerce.PaymentResponse, error) {
	p.creates.Add(1)
	if p.fail.Load() {
		return nil, errors.New("gateway unavailable")
	}
	return p.Provider.CreatePayment(ctx, req)
}

var qrisFees = commerce.FeeSchedule{Channel: "qris", Version: "2026-12", PercentBPS: 70, VATBPS: 1100,
	Rounding: commerce.RoundUp}

type fixture struct {
	co       *commerce.Checkout
	svc      commerce.OrderService
	provider *countingProvider
	catalog  *commerce.MemoryCatalogStore
	orders   *commerce.MemoryOrderStore
	now      *time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	f := &fixture{provider: &countingProvider{Provider: commercetest.NewProvider("fake", "secret")},
		catalog: commerce.NewMemoryCatalogStore(), orders: commerce.NewMemoryOrderStore(), now: new(time.Time)}
	*f.now = t0
	now := func() time.Time { return *f.now }
	cat := testCatalog()
	eb := cat["ebook"]
	eb.Fields = []commerce.CheckoutField{
		{Key: "company", Label: "Company", Type: commerce.FieldText},
		{Key: "source", Label: "Source", Type: commerce.FieldSelect, Options: []string{"ig", "tiktok"}, Required: true},
	}
	eb.Success = &commerce.SuccessBehavior{Mode: commerce.SuccessWhatsApp, Headline: "Terima kasih {{buyer_first_name}}!",
		WhatsAppPhone: "+6281100001111", WhatsAppText: "Halo, saya {{buyer_name}}, pesanan {{order_id}}"}
	for _, p := range []commerce.Product{cat["kaos"], eb} {
		if err := f.catalog.PutProduct(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	_ = f.catalog.PutCoupon(ctx, commerce.Coupon{Code: "HEMAT", Kind: commerce.CouponFixed, Amount: commerce.IDR(10000),
		MaxUses: 1})
	var n atomic.Int64
	f.co = &commerce.Checkout{Catalog: f.catalog, Orders: f.orders, Provider: f.provider,
		Fees: commerce.FeeTable{"qris": qrisFees}, StoreFeeBearer: commerce.FeeBearerMerchant, StoreName: "Toko Siti",
		Now: now, NewOrderID: func() (string, error) { return fmt.Sprintf("ORD-%03d", n.Add(1)), nil }}
	f.svc = commerce.OrderService{Orders: f.orders, Catalog: f.catalog, Now: now}
	return f
}

func digitalRequest(key string) commerce.CheckoutRequest {
	return commerce.CheckoutRequest{IdempotencyKey: key, Channel: "qris",
		Cart:   commerce.Cart{Lines: []commerce.CartLine{{ProductID: "ebook", Quantity: 1}}, Bumps: []string{"course"}},
		Buyer:  commerce.Buyer{Name: "Siti Aminah", Phone: "0812-3456-7890", Email: "Siti@Example.com"},
		Fields: map[string]string{"source": "ig"}}
}

func TestCheckoutSubmit(t *testing.T) {
	f := newFixture(t)
	res, err := f.co.Submit(t.Context(), digitalRequest("k1"))
	if err != nil {
		t.Fatal(err)
	}
	o := res.Order
	if res.RedirectURL == "" || res.RedirectURL != o.PaymentURL || res.Replayed || o.Status != commerce.OrderPendingPayment {
		t.Fatalf("result %+v", res)
	}
	if o.Totals.Total != commerce.IDR(149000) || o.Totals.CustomerTotal != commerce.IDR(149000) ||
		o.Buyer.Phone != "+6281234567890" || o.Buyer.Email != "siti@example.com" || o.Buyer.Address != nil {
		t.Errorf("order %+v", o)
	}
	var types []commerce.EventType
	for _, e := range o.History {
		types = append(types, e.Type)
		if e.At.IsZero() || e.Actor == "" {
			t.Errorf("event lacks who/when: %+v", e)
		}
	}
	if !slices.Equal(types, []commerce.EventType{commerce.EventCreated, commerce.EventPaymentCreated}) {
		t.Errorf("history %v", types)
	}

	req := digitalRequest("k2")
	req.FeeBearer = commerce.FeeBearerCustomer
	res, err = f.co.Submit(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if tt := res.Order.Totals; tt.CustomerTotal.Minor <= tt.Total.Minor || tt.MerchantNet != tt.Total {
		t.Errorf("customer-borne fee: %+v", tt)
	}
}

func TestCheckoutDuplicateSubmission(t *testing.T) {
	f := newFixture(t)
	first, err := f.co.Submit(t.Context(), digitalRequest("dup"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.co.Submit(t.Context(), digitalRequest("dup"))
	if err != nil || !again.Replayed || again.Order.ID != first.Order.ID || again.RedirectURL != first.RedirectURL {
		t.Fatalf("replay %+v %v", again, err)
	}

	var wg sync.WaitGroup
	ids := make([]string, 20)
	for i := range ids {
		wg.Go(func() {
			r, err := f.co.Submit(t.Context(), digitalRequest("burst"))
			if err != nil {
				t.Error(err)
			}
			ids[i] = r.Order.ID
		})
	}
	wg.Wait()
	counts, _ := f.orders.Counts(t.Context(), commerce.OrderFilter{})
	if counts[commerce.OrderPendingPayment] != 2 || f.provider.creates.Load() != 2 {
		t.Errorf("counts %v, payments %d; want 2 orders and 2 payments", counts, f.provider.creates.Load())
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("concurrent submissions got different orders: %v", ids)
		}
	}

	other := digitalRequest("dup")
	other.Cart.Lines[0].Quantity = 2
	_, err = f.co.Submit(t.Context(), other)
	if !errors.Is(err, commerce.ErrConflict) || commerce.HTTPStatus(err) != 409 {
		t.Errorf("key reuse with another request: %v", err)
	}
}

func TestCheckoutIgnoresClientTotals(t *testing.T) {
	f := newFixture(t)
	req := digitalRequest("k")
	req.Cart.Lines[0].ClientUnitPrice = commerce.IDR(1)
	req.Cart.ClientTotal = commerce.IDR(1000)
	req.Cart.CustomerKey = "forged"
	res, err := f.co.Submit(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	o := res.Order
	if o.Totals.CustomerTotal != commerce.IDR(149000) || o.ClientTotal != commerce.IDR(1000) ||
		o.CustomerKey != "+6281234567890" {
		t.Fatalf("server pricing must win: %+v", o)
	}
	i := slices.IndexFunc(o.History, func(e commerce.OrderEvent) bool { return e.Type == commerce.EventClientTotalMismatch })
	if i < 0 || o.History[i].Data["difference"] != "-148000 IDR" || o.History[i].Data["server_total"] != "149000 IDR" {
		t.Errorf("mismatch not recorded: %+v", o.History)
	}
}

func TestCheckoutValidation(t *testing.T) {
	physicalReq := func() commerce.CheckoutRequest {
		r := digitalRequest("p")
		r.Cart = commerce.Cart{Lines: []commerce.CartLine{{ProductID: "kaos", VariantID: "m", Quantity: 1}}}
		r.Fields, r.Buyer.Email = nil, ""
		return r
	}
	cases := []struct {
		name string
		req  func() commerce.CheckoutRequest
		want string
	}{
		{"physical needs address", physicalReq, "buyer.address=required"},
		{"digital needs email", func() commerce.CheckoutRequest {
			r := digitalRequest("d")
			r.Buyer.Email = ""
			return r
		}, "buyer.email=required"},
		{"invalid phone", func() commerce.CheckoutRequest {
			r := digitalRequest("d")
			r.Buyer.Phone = "12345"
			return r
		}, "buyer.phone=invalid"},
		{"unknown custom field", func() commerce.CheckoutRequest {
			r := digitalRequest("d")
			r.Fields["coupon_hack"] = "x"
			return r
		}, "fields.coupon_hack=unknown"},
		{"required custom field", func() commerce.CheckoutRequest {
			r := digitalRequest("d")
			delete(r.Fields, "source")
			return r
		}, "fields.source=required"},
		{"choice outside options", func() commerce.CheckoutRequest {
			r := digitalRequest("d")
			r.Fields["source"] = "radio"
			return r
		}, "fields.source=invalid"},
		{"unknown channel", func() commerce.CheckoutRequest {
			r := digitalRequest("d")
			r.Channel = "crypto"
			return r
		}, "channel=unknown"},
		{"out of stock", func() commerce.CheckoutRequest {
			r := physicalReq()
			r.Cart.Lines[0].VariantID = "s"
			return r
		}, "cart.lines.kaos=out_of_stock"},
		{"missing idempotency key", func() commerce.CheckoutRequest {
			r := digitalRequest("")
			return r
		}, "idempotency_key=required"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			_, err := f.co.Submit(t.Context(), c.req())
			if commerce.HTTPStatus(err) != 422 || !slices.Contains(fieldCodes(t, err), c.want) {
				t.Fatalf("want %s (422), got %v", c.want, err)
			}
			counts, _ := f.orders.Counts(t.Context(), commerce.OrderFilter{})
			if counts[commerce.OrderPendingPayment] != 0 || f.provider.creates.Load() != 0 {
				t.Error("an invalid submission created an order or payment")
			}
		})
	}
	f := newFixture(t)
	r := physicalReq()
	r.Buyer.Address = &commerce.Address{Street: "Jl. Mawar 1", City: "Bandung", PostalCode: "40111"}
	f.co.ShippingArrangedLater = true // shipping quotes are covered in shipping_test.go
	if _, err := f.co.Submit(t.Context(), r); err != nil {
		t.Errorf("physical with address: %v", err)
	}
}

func TestCheckoutCouponRedemption(t *testing.T) {
	f := newFixture(t)
	req := digitalRequest("a")
	req.Cart.CouponCodes = []string{"hemat"}
	res, err := f.co.Submit(t.Context(), req)
	if err != nil || res.Order.CouponCode != "HEMAT" || res.Order.Totals.Total != commerce.IDR(139000) {
		t.Fatalf("%+v %v", res.Order, err)
	}
	req = digitalRequest("b")
	req.Buyer.Phone = "081300000000"
	req.Cart.CouponCodes = []string{"HEMAT"}
	res, err = f.co.Submit(t.Context(), req)
	if err != nil || res.Order.CouponCode != "" || res.Order.Totals.Total != commerce.IDR(149000) ||
		res.Pricing.Coupons[0].Reason != commerce.CouponUsageLimit {
		t.Fatalf("exhausted coupon: %+v %v", res, err)
	}
}

func TestCheckoutPaymentFailureRetry(t *testing.T) {
	f := newFixture(t)
	f.provider.fail.Store(true)
	if _, err := f.co.Submit(t.Context(), digitalRequest("k")); err == nil {
		t.Fatal("want payment error")
	}
	o, _ := f.orders.GetByIdempotencyKey(t.Context(), "k")
	if o.PaymentURL != "" || o.History[len(o.History)-1].Type != commerce.EventPaymentFailed {
		t.Fatalf("failure not recorded: %+v", o)
	}
	f.provider.fail.Store(false)
	res, err := f.co.Submit(t.Context(), digitalRequest("k"))
	if err != nil || !res.Replayed || res.RedirectURL == "" || res.Order.ID != o.ID {
		t.Fatalf("retry: %+v %v", res, err)
	}
}

// TestOrderTotalsProperties: bump + coupon + fee totals are deterministic and
// consistent for random carts, coupons, fee schedules and bearers.
func TestOrderTotalsProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	cat := testCatalog()
	for i := range 3000 {
		cart := commerce.Cart{Lines: []commerce.CartLine{{ProductID: "kaos", VariantID: []string{"m", "xl"}[r.IntN(2)],
			Quantity: 1 + r.Int64N(3)}, {ProductID: "ebook", Quantity: 1 + r.Int64N(5)}}}
		cart.Bumps = []string{"wrap", "course"}[:r.IntN(3)]
		coupons := []commerce.CouponState{coupon("C", func(c *commerce.Coupon) {
			if r.IntN(2) == 0 {
				c.PercentBPS = 1 + r.Int64N(9999)
			} else {
				c.Kind, c.PercentBPS, c.Amount = commerce.CouponFixed, 0, commerce.IDR(1+r.Int64N(200000))
			}
		})}
		if r.IntN(2) == 0 {
			cart.CouponCodes = []string{"C"}
		}
		s := commerce.FeeSchedule{Channel: "x", Version: "v", PercentBPS: r.Int64N(500), Fixed: commerce.IDR(r.Int64N(5000)),
			VATBPS: 1100, Rounding: []commerce.RoundingMode{commerce.RoundUp, commerce.RoundHalfUp, commerce.RoundDown}[r.IntN(3)]}
		bearer := commerce.BearerSelection{StoreDefault: []commerce.FeeBearer{commerce.FeeBearerMerchant,
			commerce.FeeBearerCustomer}[r.IntN(2)]}
		pc, err := commerce.PriceCart(cart, cat, coupons, t0)
		if err != nil {
			t.Fatal(err)
		}
		a, err := commerce.QuoteCart(pc, "x", bearer, s)
		if err != nil {
			continue // e.g. a fee larger than a tiny discounted total
		}
		b, _ := commerce.QuoteCart(pc, "x", bearer, s)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("case %d: not deterministic", i)
		}
		if a.Subtotal.Minor != a.ItemsTotal.Minor+a.BumpsTotal.Minor || a.Total.Minor != a.Subtotal.Minor-a.Discount.Minor ||
			a.CustomerTotal != a.Fee.CustomerTotal || a.Fee.Subtotal != a.Total ||
			a.MerchantNet.Minor+a.Fee.Fee.Minor+a.Fee.FeeVAT.Minor != a.CustomerTotal.Minor {
			t.Fatalf("case %d: inconsistent totals %+v", i, a)
		}
		if bearer.StoreDefault == commerce.FeeBearerMerchant && a.CustomerTotal != a.Total ||
			bearer.StoreDefault == commerce.FeeBearerCustomer && a.MerchantNet.Minor < a.Total.Minor {
			t.Fatalf("case %d: bearer %s totals %+v", i, bearer.StoreDefault, a)
		}
	}
}
