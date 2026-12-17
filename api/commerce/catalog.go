package commerce

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ProductKind decides which checkout fields a product needs.
type ProductKind string

const (
	// ProductPhysical is shipped: it needs a weight and a shipping address.
	ProductPhysical ProductKind = "physical"
	// ProductDigital is delivered by link or file after payment; it never
	// needs an address.
	ProductDigital ProductKind = "digital"
)

// BuyerField names a built-in buyer field collected at checkout.
type BuyerField string

const (
	BuyerName    BuyerField = "name"
	BuyerEmail   BuyerField = "email"
	BuyerPhone   BuyerField = "phone"
	BuyerAddress BuyerField = "address"
)

// RequiredBuyerFields returns the built-in fields a checkout for products of
// the given kinds must collect, in a fixed order. Only physical products add
// BuyerAddress; digital products need an email for delivery.
func RequiredBuyerFields(kinds ...ProductKind) []BuyerField {
	out := []BuyerField{BuyerName, BuyerPhone}
	var digital, physical bool
	for _, k := range kinds {
		digital = digital || k == ProductDigital
		physical = physical || k == ProductPhysical
	}
	if digital {
		out = append(out, BuyerEmail)
	}
	if physical {
		out = append(out, BuyerAddress)
	}
	return out
}

// Product is a sellable item. Price is the fallback for variants without
// their own price.
type Product struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Kind        ProductKind `json:"kind"`
	SKU         string      `json:"sku,omitempty"`
	Price       Amount      `json:"price"`
	WeightGrams int64       `json:"weight_grams,omitempty"`
	// DeliveryURL is where a digital product is delivered after payment.
	DeliveryURL string           `json:"delivery_url,omitempty"`
	Variants    []Variant        `json:"variants,omitempty"`
	Bumps       []OrderBump      `json:"bumps,omitempty"`
	Fields      []CheckoutField  `json:"fields,omitempty"`
	Design      *CheckoutDesign  `json:"design,omitempty"`
	Success     *SuccessBehavior `json:"success,omitempty"`
	// FeeBearer is the product-level fee bearer for BearerSelection.Product.
	FeeBearer FeeBearer `json:"fee_bearer,omitempty"`
}

// Variant is one purchasable option of a product (for example size × colour).
// A zero Price falls back to the product price.
type Variant struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	SKU        string            `json:"sku,omitempty"`
	Price      Amount            `json:"price,omitzero"`
	TrackStock bool              `json:"track_stock,omitempty"`
	Stock      int64             `json:"stock,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
	// WeightGrams overrides the product weight when set.
	WeightGrams int64 `json:"weight_grams,omitempty"`
}

// OrderBump is a one-click add-on offered on a product's checkout page. It is
// always priced by the server from Price.
type OrderBump struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Price       Amount `json:"price"`
	// ProductID optionally links the bump to a catalog product (for coupon
	// scope and fulfilment).
	ProductID string `json:"product_id,omitempty"`
}

// CouponKind selects percentage or fixed-amount discounts.
type CouponKind string

const (
	CouponPercent CouponKind = "percent"
	CouponFixed   CouponKind = "fixed"
)

// Coupon is a discount code. Zero StartsAt/EndsAt leave the window open; zero
// limits mean unlimited; an empty ProductIDs list applies to the whole cart.
type Coupon struct {
	Code string     `json:"code"`
	Kind CouponKind `json:"kind"`
	// PercentBPS is the discount in basis points (1000 = 10%) for percent coupons.
	PercentBPS int64 `json:"percent_bps,omitempty"`
	// Amount is the discount for fixed coupons.
	Amount             Amount    `json:"amount,omitzero"`
	MinOrder           Amount    `json:"min_order,omitzero"`
	StartsAt           time.Time `json:"starts_at,omitzero"`
	EndsAt             time.Time `json:"ends_at,omitzero"`
	MaxUses            int64     `json:"max_uses,omitempty"`
	MaxUsesPerCustomer int64     `json:"max_uses_per_customer,omitempty"`
	ProductIDs         []string  `json:"product_ids,omitempty"`
}

// FieldType is the input type of a custom checkout field.
type FieldType string

const (
	FieldText     FieldType = "text"
	FieldTextarea FieldType = "textarea"
	FieldNumber   FieldType = "number"
	FieldEmail    FieldType = "email"
	FieldPhone    FieldType = "phone"
	FieldDate     FieldType = "date"
	FieldSelect   FieldType = "select"
	FieldRadio    FieldType = "radio"
	FieldCheckbox FieldType = "checkbox"
)

var fieldTypes = map[FieldType]bool{FieldText: true, FieldTextarea: true, FieldNumber: true, FieldEmail: true,
	FieldPhone: true, FieldDate: true, FieldSelect: true, FieldRadio: true, FieldCheckbox: true}

// CheckoutField is a merchant-defined field on the checkout form. Fields are
// shown in ascending Order, then by position.
type CheckoutField struct {
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Type        FieldType `json:"type"`
	Required    bool      `json:"required,omitempty"`
	Options     []string  `json:"options,omitempty"`
	Order       int       `json:"order,omitempty"`
	Placeholder string    `json:"placeholder,omitempty"`
	MaxLength   int       `json:"max_length,omitempty"`
}

var (
	idPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	fieldKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
)

// Validate checks the product and everything nested in it.
func (p Product) Validate() error {
	var f fieldErrs
	if !idPattern.MatchString(p.ID) {
		f.add("id", "invalid", "must be 1-64 letters, digits, '.', '_' or '-'")
	}
	if strings.TrimSpace(p.Name) == "" {
		f.add("name", "required", "is required")
	}
	switch p.Kind {
	case ProductPhysical:
		if p.WeightGrams <= 0 {
			f.add("weight_grams", "required", "a physical product needs a weight above zero")
		}
	case ProductDigital:
		if p.DeliveryURL != "" {
			if err := ValidateRedirectURL(p.DeliveryURL, nil); err != nil {
				f.add("delivery_url", "invalid", err.Error())
			}
		}
	default:
		f.add("kind", "invalid", fmt.Sprintf("must be %q or %q", ProductPhysical, ProductDigital))
	}
	if err := p.Price.Validate(); err != nil || p.Price.Minor <= 0 {
		f.add("price", "invalid", "must be a positive amount in a supported currency")
	}
	if p.FeeBearer != "" && p.FeeBearer != FeeBearerMerchant && p.FeeBearer != FeeBearerCustomer {
		f.add("fee_bearer", "invalid", "must be merchant or customer")
	}
	seen := map[string]bool{}
	for i, v := range p.Variants {
		at := fmt.Sprintf("variants[%d]", i)
		if seen[v.ID] {
			f.add(at+".id", "duplicate", fmt.Sprintf("duplicate variant id %q", v.ID))
		}
		seen[v.ID] = true
		f.nest(at, v.validate(p.Price.Currency))
	}
	seen = map[string]bool{}
	for i, b := range p.Bumps {
		at := fmt.Sprintf("bumps[%d]", i)
		if seen[b.ID] {
			f.add(at+".id", "duplicate", fmt.Sprintf("duplicate bump id %q", b.ID))
		}
		seen[b.ID] = true
		f.nest(at, b.validate(p.Price.Currency))
	}
	f.nest("fields", ValidateCheckoutFields(p.Fields))
	if p.Design != nil {
		f.nest("design", p.Design.Validate())
	}
	if p.Success != nil {
		f.nest("success", p.Success.Validate(nil))
	}
	return f.err()
}

func (v Variant) validate(cur Currency) error {
	var f fieldErrs
	if !idPattern.MatchString(v.ID) {
		f.add("id", "invalid", "must be 1-64 letters, digits, '.', '_' or '-'")
	}
	if !v.Price.IsZero() && (v.Price.Minor <= 0 || v.Price.Currency != cur) {
		f.add("price", "invalid", "must be positive and in the product currency")
	}
	if v.Stock < 0 {
		f.add("stock", "invalid", "must not be negative")
	}
	if v.WeightGrams < 0 {
		f.add("weight_grams", "invalid", "must not be negative")
	}
	return f.err()
}

func (b OrderBump) validate(cur Currency) error {
	var f fieldErrs
	if !idPattern.MatchString(b.ID) {
		f.add("id", "invalid", "must be 1-64 letters, digits, '.', '_' or '-'")
	}
	if strings.TrimSpace(b.Name) == "" {
		f.add("name", "required", "is required")
	}
	if b.Price.Minor <= 0 || b.Price.Currency != cur {
		f.add("price", "invalid", "a bump's price must be above zero and in the product currency")
	}
	return f.err()
}

// Validate checks the coupon's arithmetic and window.
func (c Coupon) Validate() error {
	var f fieldErrs
	if !idPattern.MatchString(c.Code) {
		f.add("code", "invalid", "must be 1-64 letters, digits, '.', '_' or '-'")
	}
	switch c.Kind {
	case CouponPercent:
		if c.PercentBPS <= 0 || c.PercentBPS > 10000 {
			f.add("percent_bps", "invalid", "must be between 1 and 10000")
		}
	case CouponFixed:
		if err := c.Amount.Validate(); err != nil || c.Amount.Minor <= 0 {
			f.add("amount", "invalid", "a fixed coupon needs a positive amount")
		}
	default:
		f.add("kind", "invalid", fmt.Sprintf("must be %q or %q", CouponPercent, CouponFixed))
	}
	if !c.MinOrder.IsZero() && (c.MinOrder.Minor < 0 || c.MinOrder.Validate() != nil) {
		f.add("min_order", "invalid", "must be a non-negative amount in a supported currency")
	}
	if !c.StartsAt.IsZero() && !c.EndsAt.IsZero() && !c.StartsAt.Before(c.EndsAt) {
		f.add("ends_at", "invalid", "the validity window must start before it ends")
	}
	if c.MaxUses < 0 || c.MaxUsesPerCustomer < 0 {
		f.add("max_uses", "invalid", "usage limits must not be negative")
	}
	return f.err()
}

// ValidateCheckoutFields checks types, keys (unique, snake_case) and options.
func ValidateCheckoutFields(fields []CheckoutField) error {
	var f fieldErrs
	seen := map[string]bool{}
	for i, fd := range fields {
		at := fmt.Sprintf("[%d]", i)
		switch {
		case !fieldKeyPattern.MatchString(fd.Key):
			f.add(at+".key", "invalid", "must be snake_case, starting with a letter, at most 40 characters")
		case seen[fd.Key]:
			f.add(at+".key", "duplicate", fmt.Sprintf("duplicate field key %q", fd.Key))
		}
		seen[fd.Key] = true
		if strings.TrimSpace(fd.Label) == "" {
			f.add(at+".label", "required", "is required")
		}
		if !fieldTypes[fd.Type] {
			f.add(at+".type", "unknown", fmt.Sprintf("unknown field type %q", fd.Type))
		}
		choice := fd.Type == FieldSelect || fd.Type == FieldRadio
		if choice && len(fd.Options) == 0 {
			f.add(at+".options", "required", "a choice field needs options")
		}
		if !choice && fd.Type != FieldCheckbox && len(fd.Options) > 0 {
			f.add(at+".options", "invalid", "only select, radio and checkbox fields take options")
		}
		if fd.MaxLength < 0 {
			f.add(at+".max_length", "invalid", "must not be negative")
		}
	}
	return f.err()
}
