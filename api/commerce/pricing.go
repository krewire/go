package commerce

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// CartLine is a product the buyer wants. ClientUnitPrice is what the client
// displayed; PriceCart ignores it.
type CartLine struct {
	ProductID       string `json:"product_id"`
	VariantID       string `json:"variant_id,omitempty"`
	Quantity        int64  `json:"quantity"`
	ClientUnitPrice Amount `json:"client_unit_price,omitzero"`
}

// Cart is a checkout request before pricing. Bumps lists selected order bump
// IDs; CouponCodes is evaluated in order and at most one coupon applies.
// CustomerKey (a normalised email or phone) enforces per-customer limits.
// ClientTotal is display-only and never used for pricing.
type Cart struct {
	Lines       []CartLine `json:"lines"`
	Bumps       []string   `json:"bumps,omitempty"`
	CouponCodes []string   `json:"coupon_codes,omitempty"`
	CustomerKey string     `json:"customer_key,omitempty"`
	ClientTotal Amount     `json:"client_total,omitzero"`
}

// Catalog is a snapshot of products keyed by ID, as read from a CatalogStore.
type Catalog map[string]Product

// CouponState is a coupon plus its redemption counts.
type CouponState struct {
	Coupon         Coupon           `json:"coupon"`
	Used           int64            `json:"used"`
	UsedByCustomer map[string]int64 `json:"used_by_customer,omitempty"`
}

// LineKind distinguishes product lines from bump lines.
type LineKind string

const (
	LineProduct LineKind = "product"
	LineBump    LineKind = "bump"
)

// PricedLine is one server-priced line. PriceSource says where UnitPrice came
// from: "variant", "product" or "bump".
type PricedLine struct {
	Kind        LineKind `json:"kind"`
	ProductID   string   `json:"product_id,omitempty"`
	VariantID   string   `json:"variant_id,omitempty"`
	BumpID      string   `json:"bump_id,omitempty"`
	Name        string   `json:"name"`
	SKU         string   `json:"sku,omitempty"`
	UnitPrice   Amount   `json:"unit_price"`
	Quantity    int64    `json:"quantity"`
	Total       Amount   `json:"total"`
	PriceSource string   `json:"price_source"`
	WeightGrams int64    `json:"weight_grams,omitempty"`
}

// LineRejection explains why a cart line or bump was not priced.
type LineRejection struct {
	ProductID string `json:"product_id,omitempty"`
	VariantID string `json:"variant_id,omitempty"`
	BumpID    string `json:"bump_id,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
}

// CouponReason is the outcome code of a coupon evaluation.
type CouponReason string

const (
	CouponApplied          CouponReason = "applied"
	CouponUnknown          CouponReason = "unknown"
	CouponInvalid          CouponReason = "invalid"
	CouponDuplicate        CouponReason = "duplicate"
	CouponExpired          CouponReason = "expired"
	CouponNotYetValid      CouponReason = "not_yet_valid"
	CouponUsageLimit       CouponReason = "usage_limit"
	CouponCustomerLimit    CouponReason = "customer_limit"
	CouponCustomerRequired CouponReason = "customer_required"
	CouponMinOrder         CouponReason = "min_order"
	CouponOutOfScope       CouponReason = "out_of_scope"
	CouponCurrency         CouponReason = "currency_mismatch"
	CouponNotCombinable    CouponReason = "not_combinable"
)

// CouponResult explains one submitted coupon code.
type CouponResult struct {
	Code     string       `json:"code"`
	Applied  bool         `json:"applied"`
	Reason   CouponReason `json:"reason"`
	Message  string       `json:"message"`
	Base     Amount       `json:"base,omitzero"`
	Discount Amount       `json:"discount,omitzero"`
}

// PricedCart is the server's pricing of a Cart. Total = Subtotal - Discount
// and is never negative. Lines, Coupons and Rejections form the structured
// explanation of the total.
type PricedCart struct {
	Currency         Currency        `json:"currency"`
	Lines            []PricedLine    `json:"lines"`
	ItemsTotal       Amount          `json:"items_total"`
	BumpsTotal       Amount          `json:"bumps_total"`
	Subtotal         Amount          `json:"subtotal"`
	Discount         Amount          `json:"discount"`
	Total            Amount          `json:"total"`
	Coupons          []CouponResult  `json:"coupons,omitempty"`
	Rejections       []LineRejection `json:"rejections,omitempty"`
	Kinds            []ProductKind   `json:"kinds"`
	RequiresShipping bool            `json:"requires_shipping"`
	WeightGrams      int64           `json:"weight_grams"`
}

// Err returns a *ValidationError when any line or bump was rejected or the
// cart priced nothing. Coupon rejections are not errors.
func (pc PricedCart) Err() error {
	var f fieldErrs
	if len(pc.Lines) == 0 && len(pc.Rejections) == 0 {
		f.add("lines", "empty", "the cart has no lines")
	}
	for _, r := range pc.Rejections {
		at := "lines." + r.ProductID
		if r.BumpID != "" {
			at = "bumps." + r.BumpID
		}
		f.add(at, r.Code, r.Message)
	}
	return f.err()
}

// AppliedCoupon returns the applied coupon code, or "".
func (pc PricedCart) AppliedCoupon() string {
	for _, c := range pc.Coupons {
		if c.Applied {
			return c.Code
		}
	}
	return ""
}

// Explain renders the structured explanation as sentences, in a fixed order.
func (pc PricedCart) Explain() []string {
	var out []string
	for _, l := range pc.Lines {
		out = append(out, fmt.Sprintf("%s %q: %d × %s (%s price) = %s", l.Kind, l.Name, l.Quantity,
			l.UnitPrice, l.PriceSource, l.Total))
	}
	for _, r := range pc.Rejections {
		out = append(out, fmt.Sprintf("rejected %s%s: %s (%s)", r.ProductID, r.BumpID, r.Message, r.Code))
	}
	for _, c := range pc.Coupons {
		if c.Applied {
			out = append(out, fmt.Sprintf("coupon %s applied: %s off %s", c.Code, c.Discount, c.Base))
		} else {
			out = append(out, fmt.Sprintf("coupon %s rejected: %s (%s)", c.Code, c.Message, c.Reason))
		}
	}
	return append(out, fmt.Sprintf("subtotal %s - discount %s = total %s", pc.Subtotal, pc.Discount, pc.Total))
}

// PriceCart prices cart from catalog and coupons at now. It is pure and
// deterministic, uses integers only and ignores every price sent by the
// client. The error is non-nil only on int64 overflow; rejected lines are
// reported in Rejections (see Err) and rejected coupons in Coupons.
func PriceCart(cart Cart, catalog Catalog, coupons []CouponState, now time.Time) (PricedCart, error) {
	pc := PricedCart{Kinds: []ProductKind{}}
	requested := map[[2]string]int64{}
	reject := func(r LineRejection) { pc.Rejections = append(pc.Rejections, r) }
	var items, bumps int64
	var inCart []Product
	for _, cl := range cart.Lines {
		r := LineRejection{ProductID: cl.ProductID, VariantID: cl.VariantID}
		p, ok := catalog[cl.ProductID]
		if !ok {
			r.Code, r.Message = "unknown_product", "product is not in the catalog"
			reject(r)
			continue
		}
		if cl.Quantity <= 0 || cl.Quantity > 10000 {
			r.Code, r.Message = "invalid_quantity", "quantity must be between 1 and 10000"
			reject(r)
			continue
		}
		line := PricedLine{Kind: LineProduct, ProductID: p.ID, Name: p.Name, SKU: p.SKU, UnitPrice: p.Price,
			Quantity: cl.Quantity, PriceSource: "product", WeightGrams: p.WeightGrams}
		if len(p.Variants) > 0 || cl.VariantID != "" {
			i := slices.IndexFunc(p.Variants, func(v Variant) bool { return v.ID == cl.VariantID })
			if i < 0 {
				r.Code, r.Message = "unknown_variant", "choose one of the product's variants"
				reject(r)
				continue
			}
			v := p.Variants[i]
			key := [2]string{p.ID, v.ID}
			requested[key] += cl.Quantity
			if v.TrackStock && v.Stock < requested[key] {
				r.Code, r.Message = "out_of_stock", fmt.Sprintf("variant %q has %d in stock", v.Name, v.Stock)
				reject(r)
				continue
			}
			line.VariantID, line.Name = v.ID, p.Name+" - "+v.Name
			if v.SKU != "" {
				line.SKU = v.SKU
			}
			if !v.Price.IsZero() {
				line.UnitPrice, line.PriceSource = v.Price, "variant"
			}
			if v.WeightGrams > 0 {
				line.WeightGrams = v.WeightGrams
			}
		}
		if line.UnitPrice.Minor <= 0 || line.UnitPrice.Validate() != nil {
			r.Code, r.Message = "invalid_price", "catalog price is not a positive supported amount"
			reject(r)
			continue
		}
		if pc.Currency == "" {
			pc.Currency = line.UnitPrice.Currency
		}
		if line.UnitPrice.Currency != pc.Currency {
			r.Code, r.Message = "currency_mismatch", "all lines must share the cart currency "+string(pc.Currency)
			reject(r)
			continue
		}
		var err error
		if line.Total, err = mulAmount(line.UnitPrice, cl.Quantity); err != nil {
			return PricedCart{}, err
		}
		if line.WeightGrams, err = mulInt(max(line.WeightGrams, 0), cl.Quantity); err != nil {
			return PricedCart{}, err
		}
		if items, err = addInt(items, line.Total.Minor); err != nil {
			return PricedCart{}, err
		}
		if pc.WeightGrams, err = addInt(pc.WeightGrams, line.WeightGrams); err != nil {
			return PricedCart{}, err
		}
		if !slices.Contains(pc.Kinds, p.Kind) {
			pc.Kinds = append(pc.Kinds, p.Kind)
		}
		pc.RequiresShipping = pc.RequiresShipping || p.Kind == ProductPhysical
		pc.Lines = append(pc.Lines, line)
		if !slices.ContainsFunc(inCart, func(q Product) bool { return q.ID == p.ID }) {
			inCart = append(inCart, p)
		}
	}
	seenBump := map[string]bool{}
	for _, id := range cart.Bumps {
		r := LineRejection{BumpID: id}
		if seenBump[id] {
			r.Code, r.Message = "duplicate", "bump selected more than once"
			reject(r)
			continue
		}
		seenBump[id] = true
		b, owner, ok := findBump(inCart, id)
		if !ok {
			r.Code, r.Message = "unknown_bump", "bump is not offered by any product in the cart"
			reject(r)
			continue
		}
		if b.Price.Minor <= 0 || b.Price.Currency != pc.Currency {
			r.Code, r.Message = "invalid_price", "bump price is not positive in the cart currency"
			reject(r)
			continue
		}
		pid := b.ProductID
		if pid == "" {
			pid = owner
		}
		pc.Lines = append(pc.Lines, PricedLine{Kind: LineBump, ProductID: pid, BumpID: b.ID, Name: b.Name,
			UnitPrice: b.Price, Quantity: 1, Total: b.Price, PriceSource: "bump"})
		var err error
		if bumps, err = addInt(bumps, b.Price.Minor); err != nil {
			return PricedCart{}, err
		}
	}
	subtotal, err := addInt(items, bumps)
	if err != nil {
		return PricedCart{}, err
	}
	cur := pc.Currency
	pc.ItemsTotal, pc.BumpsTotal, pc.Subtotal = NewAmount(items, cur), NewAmount(bumps, cur), NewAmount(subtotal, cur)
	discount, err := pc.applyCoupons(cart, coupons, now)
	if err != nil {
		return PricedCart{}, err
	}
	pc.Discount, pc.Total = NewAmount(discount, cur), NewAmount(subtotal-discount, cur)
	return pc, nil
}

func findBump(products []Product, id string) (OrderBump, string, bool) {
	for _, p := range products {
		for _, b := range p.Bumps {
			if b.ID == id {
				return b, p.ID, true
			}
		}
	}
	return OrderBump{}, "", false
}

// applyCoupons evaluates each code in order; the first valid one applies and
// later valid ones are reported as not combinable.
func (pc *PricedCart) applyCoupons(cart Cart, coupons []CouponState, now time.Time) (int64, error) {
	var discount int64
	applied, seen := false, map[string]bool{}
	for _, raw := range cart.CouponCodes {
		code := NormalizeCouponCode(raw)
		res := CouponResult{Code: code}
		i := slices.IndexFunc(coupons, func(s CouponState) bool { return NormalizeCouponCode(s.Coupon.Code) == code })
		var base, d int64
		var err error
		switch {
		case seen[code]:
			res.Reason, res.Message = CouponDuplicate, "code submitted more than once"
		case i < 0:
			res.Reason, res.Message = CouponUnknown, "no such coupon"
		default:
			res.Reason, res.Message, base, d, err = evalCoupon(*pc, coupons[i], cart.CustomerKey, now)
			if err != nil {
				return 0, err
			}
		}
		seen[code] = true
		if res.Reason == CouponApplied && applied {
			res.Reason, res.Message = CouponNotCombinable, "another coupon is already applied"
		}
		if res.Reason == CouponApplied {
			applied, discount = true, d
			res.Applied = true
			res.Base, res.Discount = NewAmount(base, pc.Currency), NewAmount(d, pc.Currency)
		}
		pc.Coupons = append(pc.Coupons, res)
	}
	return discount, nil
}

func evalCoupon(pc PricedCart, s CouponState, customer string, now time.Time) (CouponReason, string, int64, int64, error) {
	c := s.Coupon
	switch {
	case c.Validate() != nil:
		return CouponInvalid, "coupon is misconfigured", 0, 0, nil
	case !c.StartsAt.IsZero() && now.Before(c.StartsAt):
		return CouponNotYetValid, "valid from " + c.StartsAt.UTC().Format(time.RFC3339), 0, 0, nil
	case !c.EndsAt.IsZero() && !now.Before(c.EndsAt):
		return CouponExpired, "expired at " + c.EndsAt.UTC().Format(time.RFC3339), 0, 0, nil
	case c.MaxUses > 0 && s.Used >= c.MaxUses:
		return CouponUsageLimit, fmt.Sprintf("used %d of %d times", s.Used, c.MaxUses), 0, 0, nil
	case c.MaxUsesPerCustomer > 0 && customer == "":
		return CouponCustomerRequired, "a per-customer limit needs the buyer's identity", 0, 0, nil
	case c.MaxUsesPerCustomer > 0 && s.UsedByCustomer[customer] >= c.MaxUsesPerCustomer:
		return CouponCustomerLimit, fmt.Sprintf("customer already used it %d times (limit %d)",
			s.UsedByCustomer[customer], c.MaxUsesPerCustomer), 0, 0, nil
	}
	for _, a := range []Amount{c.Amount, c.MinOrder} {
		if !a.IsZero() && a.Currency != pc.Currency {
			return CouponCurrency, "coupon is in " + string(a.Currency), 0, 0, nil
		}
	}
	if c.MinOrder.Minor > pc.Subtotal.Minor {
		return CouponMinOrder, fmt.Sprintf("needs a subtotal of at least %s", c.MinOrder), 0, 0, nil
	}
	var base int64
	for _, l := range pc.Lines {
		if len(c.ProductIDs) == 0 || slices.Contains(c.ProductIDs, l.ProductID) {
			base += l.Total.Minor // cannot overflow: bounded by the checked subtotal
		}
	}
	if base == 0 {
		return CouponOutOfScope, "no line in the cart is covered by this coupon", 0, 0, nil
	}
	d := min(c.Amount.Minor, base)
	if c.Kind == CouponPercent {
		var err error
		if d, err = mulDivRound(base, c.PercentBPS, 10000, RoundDown); err != nil {
			return "", "", 0, 0, err
		}
		d = min(d, base)
	}
	return CouponApplied, "applied", base, d, nil
}

// NormalizeCouponCode trims and upper-cases a coupon code for lookup.
func NormalizeCouponCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

func mulAmount(a Amount, q int64) (Amount, error) {
	m, err := mulInt(a.Minor, q)
	return NewAmount(m, a.Currency), err
}

// mulInt multiplies non-negative a and b with an overflow check.
func mulInt(a, b int64) (int64, error) {
	if a < 0 || b < 0 {
		return 0, feeErr(FeeInvalidInput, "negative operand %d × %d", a, b)
	}
	if b != 0 && a > math.MaxInt64/b {
		return 0, feeErr(FeeOverflow, "%d × %d overflows int64", a, b)
	}
	return a * b, nil
}

func addInt(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, feeErr(FeeOverflow, "%d + %d overflows int64", a, b)
	}
	return a + b, nil
}
