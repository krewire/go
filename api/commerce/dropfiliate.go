package commerce

import (
	"fmt"
	"math"
)

// MinMargin is a store's minimum dropfiliate margin: the selling price must
// be at least base + ceil(base × PercentBPS / 10000) + Fixed. Core has no
// default; the numbers are store configuration (for example 1000 bps and
// Rp5,000).
type MinMargin struct {
	PercentBPS int64  `json:"percent_bps"`
	Fixed      Amount `json:"fixed,omitzero"`
}

// MinSellingPrice returns the lowest selling price allowed for base under m.
// The percentage part is rounded up so the minimum is never understated.
func MinSellingPrice(base Amount, m MinMargin) (Amount, error) {
	if m.PercentBPS < 0 || m.Fixed.Minor < 0 || base.Minor < 0 {
		return Amount{}, ledgerErr(LedgerInvalidEntry, "margin and base must not be negative")
	}
	if m.Fixed.Minor != 0 && m.Fixed.Currency != base.Currency {
		return Amount{}, ledgerErr(LedgerInvalidEntry, "fixed margin %s is not in %s", m.Fixed, base.Currency)
	}
	pct, err := mulDivRound(base.Minor, m.PercentBPS, bpsDenominator, RoundUp)
	if err != nil {
		return Amount{}, err
	}
	if pct > math.MaxInt64-base.Minor-m.Fixed.Minor {
		return Amount{}, ledgerErr(LedgerInvalidEntry, "minimum selling price overflows")
	}
	return NewAmount(base.Minor+pct+m.Fixed.Minor, base.Currency), nil
}

// DropfiliateListing is a dropfiliate's resale of a store product: the store
// sets BasePrice, the dropfiliate (Owner) sets SellingPrice and keeps the
// markup. Keep a copy of the listing with the order (Sale.Listing) so later
// changes do not affect it.
type DropfiliateListing struct {
	ID        string `json:"id"`
	Store     string `json:"store"`
	Owner     string `json:"owner"`
	ProductID string `json:"product_id"`
	VariantID string `json:"variant_id,omitempty"`
	BasePrice Amount `json:"base_price"`
	// SellingPrice is the unit price the buyer pays.
	SellingPrice Amount `json:"selling_price"`
	// OwnerCustomerKeys are the owner's own emails and phones (rule D5).
	OwnerCustomerKeys []string `json:"owner_customer_keys,omitempty"`
}

// Validate checks the listing against the store's minimum margin (rule D1).
// A selling price below the minimum fails with code below_min_margin and a
// message naming the minimum.
func (l DropfiliateListing) Validate(m MinMargin) error {
	var f fieldErrs
	if l.ID == "" || l.Owner == "" || l.ProductID == "" {
		f.add("listing", "required", "listing needs an ID, an owner and a product")
	}
	if l.BasePrice.Minor <= 0 || l.BasePrice.Validate() != nil {
		f.add("base_price", "invalid", "base price must be a positive amount")
		return f.err()
	}
	if l.SellingPrice.Currency != l.BasePrice.Currency {
		f.add("selling_price", "currency_mismatch", "selling price must be in "+string(l.BasePrice.Currency))
		return f.err()
	}
	minPrice, err := MinSellingPrice(l.BasePrice, m)
	if err != nil {
		f.add("min_margin", "invalid", err.Error())
	} else if l.SellingPrice.Minor < minPrice.Minor {
		f.add("selling_price", "below_min_margin", fmt.Sprintf(
			"selling price %s is below the minimum %s (base %s + %d bps rounded up + fixed %d) [%s]",
			l.SellingPrice.Decimal(), minPrice.Decimal(), l.BasePrice.Decimal(), m.PercentBPS, m.Fixed.Minor, RuleMinMargin))
	}
	return f.err()
}

// ApplyListing returns a copy of catalog in which the listed product (or
// variant) is priced at the listing's selling price, for pricing a
// dropfiliate's checkout with PriceCart.
func ApplyListing(c Catalog, l DropfiliateListing) (Catalog, error) {
	p, ok := c[l.ProductID]
	if !ok {
		return nil, ledgerErr(LedgerNotFound, "listing %s: product %s is not in the catalog", l.ID, l.ProductID)
	}
	out := make(Catalog, len(c))
	for k, v := range c {
		out[k] = v
	}
	p.Variants = append([]Variant(nil), p.Variants...)
	if l.VariantID == "" {
		p.Price = l.SellingPrice
		for i := range p.Variants {
			p.Variants[i].Price = l.SellingPrice
		}
	} else {
		found := false
		for i := range p.Variants {
			if p.Variants[i].ID == l.VariantID {
				p.Variants[i].Price, found = l.SellingPrice, true
			}
		}
		if !found {
			return nil, ledgerErr(LedgerNotFound, "listing %s: variant %s not found", l.ID, l.VariantID)
		}
	}
	out[l.ProductID] = p
	return out, nil
}

// DiscountBearer says who bears a coupon discount on a listed line.
type DiscountBearer string

const (
	DiscountByStore       DiscountBearer = "store"
	DiscountByDropfiliate DiscountBearer = "dropfiliate"
)

// MarkupCalc is a dropfiliate markup computed from an order.
type MarkupCalc struct {
	Listing   DropfiliateListing `json:"listing"`
	Quantity  int64              `json:"quantity"`
	Gross     Amount             `json:"gross"`
	Discount  Amount             `json:"discount"`
	Markup    Amount             `json:"markup"`
	Earned    bool               `json:"earned"`
	Rule      CollabRule         `json:"rule"`
	Detail    string             `json:"detail"`
	Bearer    DiscountBearer     `json:"bearer"`
	RuleTrail []CollabRule       `json:"rules"`
}

// Markup computes the markup of listing l on order o (rules D2–D5, C5). l
// must be the snapshot taken when the order was placed.
func Markup(o Order, l DropfiliateListing, bearer DiscountBearer) (MarkupCalc, error) {
	if bearer == "" {
		bearer = DiscountByStore
	}
	if bearer != DiscountByStore && bearer != DiscountByDropfiliate {
		return MarkupCalc{}, ledgerErr(LedgerInvalidEntry, "unknown discount bearer %q", bearer)
	}
	cur := l.SellingPrice.Currency
	m := MarkupCalc{Listing: l, Bearer: bearer, Gross: NewAmount(0, cur), Discount: NewAmount(0, cur),
		Markup: NewAmount(0, cur), RuleTrail: []CollabRule{RuleOrderSnapshot, RuleMarkup}}
	weights := make([]int64, len(o.Lines))
	listed := make([]bool, len(o.Lines))
	for i, ln := range o.Lines {
		weights[i] = ln.Total.Minor
		if ln.Kind == LineBump || ln.ProductID != l.ProductID || l.VariantID != "" && ln.VariantID != l.VariantID {
			continue
		}
		if ln.UnitPrice != l.SellingPrice {
			m.Rule, m.Detail = RuleListingMismatch, fmt.Sprintf("line priced %s, listing sells at %s", ln.UnitPrice,
				l.SellingPrice)
			return m, nil
		}
		listed[i] = true
		m.Quantity += ln.Quantity
	}
	if m.Quantity == 0 {
		m.Rule, m.Detail = RuleListingMismatch, "order has no line of the listed product"
		return m, nil
	}
	unit := l.SellingPrice.Minor - l.BasePrice.Minor
	gross, err := mulInt(unit, m.Quantity)
	if err != nil {
		return MarkupCalc{}, err
	}
	m.Gross.Minor, m.Markup.Minor = gross, gross
	if bearer == DiscountByDropfiliate && o.Totals.Discount.Minor > 0 {
		m.RuleTrail = append(m.RuleTrail, RuleDiscountBearer)
		alloc, err := allocate(o.Totals.Discount.Minor, weights)
		if err != nil {
			return MarkupCalc{}, err
		}
		for i, ok := range listed {
			if ok {
				m.Discount.Minor += alloc[i]
			}
		}
		m.Markup.Minor = max(gross-m.Discount.Minor, 0)
	}
	if containsKey(l.OwnerCustomerKeys, o.CustomerKey) && o.CustomerKey != "" {
		m.Rule, m.Detail, m.Markup.Minor = RuleSelfPurchase, "buyer is the listing owner "+l.Owner, 0
		return m, nil
	}
	m.Earned = m.Markup.Minor > 0
	m.Rule, m.Detail = RuleMarkup, fmt.Sprintf("(%d − %d) × %d − discount %d", l.SellingPrice.Minor,
		l.BasePrice.Minor, m.Quantity, m.Discount.Minor)
	return m, nil
}
