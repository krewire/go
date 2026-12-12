package commerce_test

import (
	"slices"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
	"github.com/krewire/krewire/commerce/commercetest"
)

// shipFixture is a checkout with a quoter whose quotes it looks up.
func shipFixture(t *testing.T) (*fixture, *commerce.ShippingQuoter, *commercetest.ShippingProvider) {
	t.Helper()
	f := newFixture(t)
	fake := commercetest.NewShippingProvider("fake",
		commerce.Rate{Courier: "jne", Service: "reg", Price: commerce.IDR(18000)},
		commerce.Rate{Courier: "sicepat", Service: "best", Price: commerce.IDR(22000)})
	q := &commerce.ShippingQuoter{Provider: fake, Quotes: &commerce.MemoryQuoteStore{}, Now: func() time.Time { return *f.now }}
	f.co.Shipping = q.Quotes
	return f, q, fake
}

func physicalCheckout(key string, qty int64) commerce.CheckoutRequest {
	r := digitalRequest(key)
	r.Cart = commerce.Cart{Lines: []commerce.CartLine{{ProductID: "kaos", VariantID: "m", Quantity: qty}}}
	r.Fields, r.Buyer.Email = nil, ""
	r.Buyer.Address = &commerce.Address{Street: "Jl. Mawar 1", City: "Bandung", PostalCode: "40111", AreaID: "A-DEST"}
	return r
}

func quoteFor(t *testing.T, q *commerce.ShippingQuoter, grams int64) commerce.Rate {
	t.Helper()
	rates, err := q.Quote(t.Context(), commerce.RateRequest{Origin: commerce.Address{PostalCode: "12250"},
		Destination: commerce.Address{PostalCode: "40111", AreaID: "A-DEST"}, Parcel: commerce.Parcel{WeightGrams: grams}})
	if err != nil {
		t.Fatal(err)
	}
	return rates[0]
}

func TestCheckoutRefusesUnquotedPhysicalOrder(t *testing.T) {
	f, q, _ := shipFixture(t)
	_, err := f.co.Submit(t.Context(), physicalCheckout("a", 1))
	if commerce.HTTPStatus(err) != 422 || !slices.Contains(fieldCodes(t, err), "shipping_quote_id=required") {
		t.Fatalf("unquoted physical order: %v", err)
	}
	r := physicalCheckout("b", 1)
	r.ShippingQuoteID = "nope"
	if _, err = f.co.Submit(t.Context(), r); !slices.Contains(fieldCodes(t, err), "shipping_quote_id=not_found") {
		t.Fatalf("unknown quote: %v", err)
	}
	rate := quoteFor(t, q, 250)
	*f.now = rate.ExpiresAt
	r = physicalCheckout("c", 1)
	r.ShippingQuoteID = rate.QuoteID
	if _, err = f.co.Submit(t.Context(), r); !slices.Contains(fieldCodes(t, err), "shipping_quote_id=expired") {
		t.Fatalf("expired quote: %v", err)
	}
	counts, _ := f.orders.Counts(t.Context(), commerce.OrderFilter{})
	if counts[commerce.OrderPendingPayment] != 0 || f.provider.creates.Load() != 0 {
		t.Fatal("a refused checkout created an order or payment")
	}
	// Quoting again succeeds.
	rate = quoteFor(t, q, 250)
	r = physicalCheckout("d", 1)
	r.ShippingQuoteID = rate.QuoteID
	if _, err = f.co.Submit(t.Context(), r); err != nil {
		t.Fatalf("fresh quote: %v", err)
	}
}

func TestCheckoutQuoteMustMatchCart(t *testing.T) {
	f, q, _ := shipFixture(t)
	rate := quoteFor(t, q, 250)
	r := physicalCheckout("a", 2) // 500 g, quote was for 250 g
	r.ShippingQuoteID = rate.QuoteID
	if _, err := f.co.Submit(t.Context(), r); !slices.Contains(fieldCodes(t, err), "shipping_quote_id=weight_mismatch") {
		t.Fatalf("weight: %v", err)
	}
	r = physicalCheckout("b", 1)
	r.Buyer.Address.PostalCode = "12250"
	r.ShippingQuoteID = rate.QuoteID
	if _, err := f.co.Submit(t.Context(), r); !slices.Contains(fieldCodes(t, err), "shipping_quote_id=destination_mismatch") {
		t.Fatalf("destination: %v", err)
	}
	d := digitalRequest("c")
	d.ShippingQuoteID = rate.QuoteID
	if _, err := f.co.Submit(t.Context(), d); !slices.Contains(fieldCodes(t, err), "shipping_quote_id=not_applicable") {
		t.Fatalf("digital: %v", err)
	}
	f.co.Shipping = nil
	r = physicalCheckout("e", 1)
	r.ShippingQuoteID = rate.QuoteID
	if _, err := f.co.Submit(t.Context(), r); !slices.Contains(fieldCodes(t, err), "shipping_quote_id=unavailable") {
		t.Fatalf("no lookup: %v", err)
	}
}

func TestCheckoutChargesStoredQuote(t *testing.T) {
	f, q, fake := shipFixture(t)
	rate := quoteFor(t, q, 250)
	r := physicalCheckout("a", 1)
	r.ShippingQuoteID = rate.QuoteID
	res, err := f.co.Submit(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	o := res.Order
	tot := o.Totals
	if o.Shipping == nil || o.Shipping.Mode != commerce.ShippingQuoted || o.Shipping.Rate.QuoteID != rate.QuoteID ||
		tot.Shipping != commerce.IDR(18000) || tot.Total != commerce.IDR(100000) ||
		tot.Fee.Subtotal != commerce.IDR(118000) || tot.CustomerTotal != commerce.IDR(118000) {
		t.Fatalf("shipping not charged from the stored quote: %+v %+v", o.Shipping, tot)
	}
	// The provider's price changes; the stored quote is still what is charged
	// and nothing is re-fetched.
	fake.Table[0].Price = commerce.IDR(99000)
	calls := len(fake.Requests())
	r = physicalCheckout("b", 1)
	r.ShippingQuoteID = rate.QuoteID
	res, err = f.co.Submit(t.Context(), r)
	if err != nil || res.Order.Totals.Shipping != commerce.IDR(18000) || len(fake.Requests()) != calls {
		t.Fatalf("re-fetched or changed price: %+v %v", res.Order.Totals, err)
	}
	got, _ := f.orders.Get(t.Context(), o.ID)
	if got.Shipping.Rate.Price != commerce.IDR(18000) || got.Shipping.Rate.Inputs.ActualGrams != 250 {
		t.Fatalf("stored order lost its quote: %+v", got.Shipping)
	}
}

func TestCheckoutShippingArrangedLater(t *testing.T) {
	f, _, _ := shipFixture(t)
	f.co.ShippingArrangedLater = true
	res, err := f.co.Submit(t.Context(), physicalCheckout("a", 1))
	if err != nil || res.Order.Shipping == nil || res.Order.Shipping.Mode != commerce.ShippingArrangedLater ||
		res.Order.Shipping.Rate != nil || !res.Order.Totals.Shipping.IsZero() ||
		res.Order.Totals.CustomerTotal != commerce.IDR(100000) {
		t.Fatalf("arranged later: %+v %v", res.Order, err)
	}
	if res, err = f.co.Submit(t.Context(), digitalRequest("b")); err != nil || res.Order.Shipping != nil {
		t.Fatalf("digital orders carry no shipping: %+v %v", res.Order.Shipping, err)
	}
}
