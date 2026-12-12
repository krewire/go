package commerce

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ShippingMode records how an order's shipping is charged.
type ShippingMode string

const (
	// ShippingQuoted charges the stored quote in Rate.
	ShippingQuoted ShippingMode = "quoted"
	// ShippingArrangedLater charges nothing now; the store told the buyer
	// shipping is arranged after the order (Checkout.ShippingArrangedLater).
	ShippingArrangedLater ShippingMode = "arranged_later"
)

// OrderShipping is the shipping decision stored on a physical order. The
// amount charged is always Rate.Price as quoted, never a re-fetched price.
type OrderShipping struct {
	Mode ShippingMode `json:"mode"`
	Rate *Rate        `json:"rate,omitempty"`
}

// QuoteCartShipping is QuoteCart with a shipping charge: the fee base and the
// customer total include shipping, and Totals.Shipping shows it.
func QuoteCartShipping(pc PricedCart, shipping Amount, channel string, bearer BearerSelection, s FeeSchedule) (OrderTotals, error) {
	if shipping.IsZero() || shipping.Minor == 0 {
		return QuoteCart(pc, channel, bearer, s)
	}
	if err := pc.Err(); err != nil {
		return OrderTotals{}, err
	}
	if shipping.Currency != pc.Total.Currency || shipping.Minor < 0 {
		var f fieldErrs
		f.add("shipping", "currency_mismatch", "shipping must be a non-negative amount in the cart currency")
		return OrderTotals{}, f.err()
	}
	base, err := addInt(pc.Total.Minor, shipping.Minor)
	if err != nil {
		return OrderTotals{}, err
	}
	withShip := pc
	withShip.Total = NewAmount(base, pc.Total.Currency)
	t, err := QuoteCart(withShip, channel, bearer, s)
	if err != nil {
		return OrderTotals{}, err
	}
	t.Total, t.Shipping = pc.Total, shipping
	return t, nil
}

// resolveShipping decides the shipping of a checkout. A physical cart needs a
// stored, unexpired quote that matches its weight, destination and currency,
// unless the store arranges shipping later. Digital carts take no quote.
func (c *Checkout) resolveShipping(ctx context.Context, req CheckoutRequest, pc PricedCart, buyer Buyer,
	now time.Time) (*OrderShipping, error) {
	var f fieldErrs
	const at = "shipping_quote_id"
	switch {
	case !pc.RequiresShipping:
		if req.ShippingQuoteID != "" {
			f.add(at, "not_applicable", "the cart has nothing to ship")
		}
		return nil, f.err()
	case req.ShippingQuoteID == "" && c.ShippingArrangedLater:
		return &OrderShipping{Mode: ShippingArrangedLater}, nil
	case req.ShippingQuoteID == "":
		f.add(at, "required", "physical products need a shipping quote; quote shipping first")
		return nil, f.err()
	case c.Shipping == nil:
		f.add(at, "unavailable", "this store does not quote shipping")
		return nil, f.err()
	}
	r, err := c.Shipping.GetQuote(ctx, req.ShippingQuoteID)
	if errors.Is(err, ErrQuoteNotFound) {
		f.add(at, "not_found", "unknown shipping quote; quote shipping again")
		return nil, f.err()
	} else if err != nil {
		return nil, err
	}
	if r.Expired(now) {
		f.add(at, "expired", fmt.Sprintf("the shipping quote expired at %s; quote shipping again",
			r.ExpiresAt.UTC().Format(time.RFC3339)))
	}
	if r.Inputs.ActualGrams != pc.WeightGrams {
		f.add(at, "weight_mismatch", fmt.Sprintf("the quote is for %d g but the cart weighs %d g; quote again",
			r.Inputs.ActualGrams, pc.WeightGrams))
	}
	if a := buyer.Address; a != nil && (r.Inputs.DestinationPostalCode != "" && a.PostalCode != r.Inputs.DestinationPostalCode ||
		r.Inputs.DestinationAreaID != "" && a.AreaID != "" && a.AreaID != r.Inputs.DestinationAreaID) {
		f.add(at, "destination_mismatch", "the quote is for another destination; quote again")
	}
	if r.Price.Currency != pc.Total.Currency {
		f.add(at, "currency_mismatch", "the quote is not in the cart currency")
	}
	if err := f.err(); err != nil {
		return nil, err
	}
	return &OrderShipping{Mode: ShippingQuoted, Rate: &r}, nil
}
