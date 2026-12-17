package commerce

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// OrderTotals is the deterministic money breakdown of an order: catalog
// pricing (PriceCart) followed by the fee quote (Quote) on the discounted
// total. CustomerTotal is the amount charged.
type OrderTotals struct {
	ItemsTotal Amount `json:"items_total"`
	BumpsTotal Amount `json:"bumps_total"`
	Subtotal   Amount `json:"subtotal"`
	Discount   Amount `json:"discount"`
	Total      Amount `json:"total"`
	// Shipping is the quoted shipping charge (zero when none or arranged
	// later); the fee base is Total + Shipping.
	Shipping      Amount    `json:"shipping,omitzero"`
	Fee           Breakdown `json:"fee"`
	CustomerTotal Amount    `json:"customer_total"`
	MerchantNet   Amount    `json:"merchant_net"`
}

// QuoteCart combines a priced cart with the fee schedule of channel. It is
// pure: the same inputs always give the same totals.
func QuoteCart(pc PricedCart, channel string, bearer BearerSelection, s FeeSchedule) (OrderTotals, error) {
	if err := pc.Err(); err != nil {
		return OrderTotals{}, err
	}
	if pc.Total.Minor <= 0 {
		var f fieldErrs
		f.add("total", "not_positive", "the order total after discounts must be above zero")
		return OrderTotals{}, f.err()
	}
	b, err := Quote(pc.Total, channel, bearer, s)
	if err != nil {
		return OrderTotals{}, err
	}
	return OrderTotals{ItemsTotal: pc.ItemsTotal, BumpsTotal: pc.BumpsTotal, Subtotal: pc.Subtotal,
		Discount: pc.Discount, Total: pc.Total, Fee: b, CustomerTotal: b.CustomerTotal, MerchantNet: b.MerchantNet}, nil
}

const maxFieldValue = 2000

var (
	numberValue = regexp.MustCompile(`^-?[0-9]{1,18}(\.[0-9]{1,9})?$`)
	boolValues  = []string{"", "true", "false"}
)

// ValidateFieldValues checks submitted custom field values against their
// definitions: required fields, unknown keys, choices, numbers, emails,
// phones, dates (YYYY-MM-DD) and lengths. Checkbox fields with options take a
// comma-separated subset; without options they take "true" or "false".
func ValidateFieldValues(fields []CheckoutField, values map[string]string) error {
	var f fieldErrs
	byKey := map[string]CheckoutField{}
	for _, fd := range fields {
		byKey[fd.Key] = fd
	}
	for _, k := range sortedKeys(values) {
		if _, ok := byKey[k]; !ok {
			f.add("fields."+k, "unknown", "no such checkout field")
		}
	}
	for _, fd := range fields {
		at, v := "fields."+fd.Key, strings.TrimSpace(values[fd.Key])
		if v == "" || fd.Type == FieldCheckbox && len(fd.Options) == 0 && v == "false" {
			if fd.Required {
				f.add(at, "required", "is required")
			}
			if v == "" {
				continue
			}
		}
		limit := maxFieldValue
		if fd.MaxLength > 0 {
			limit = min(fd.MaxLength, maxFieldValue)
		}
		if utf8.RuneCountInString(v) > limit {
			f.add(at, "too_long", fmt.Sprintf("at most %d characters", limit))
			continue
		}
		var bad bool
		switch fd.Type {
		case FieldNumber:
			bad = !numberValue.MatchString(v)
		case FieldEmail:
			_, err := NormalizeEmail(v)
			bad = err != nil
		case FieldPhone:
			_, err := NormalizePhone(v)
			bad = err != nil
		case FieldDate:
			_, err := time.Parse(time.DateOnly, v)
			bad = err != nil
		case FieldSelect, FieldRadio:
			bad = !slices.Contains(fd.Options, v)
		case FieldCheckbox:
			if len(fd.Options) == 0 {
				bad = !slices.Contains(boolValues, v)
				break
			}
			for _, part := range strings.Split(v, ",") {
				bad = bad || !slices.Contains(fd.Options, strings.TrimSpace(part))
			}
		}
		if bad {
			f.add(at, "invalid", fmt.Sprintf("is not a valid %s value", fd.Type))
		}
	}
	return f.err()
}

// normalizeBuyer validates the buyer for the given product kinds and returns
// it normalised (E.164 phone, lower-case email).
func normalizeBuyer(b Buyer, kinds []ProductKind) (Buyer, error) {
	var f fieldErrs
	b.Name = strings.TrimSpace(b.Name)
	need := RequiredBuyerFields(kinds...)
	if b.Name == "" || len(b.Name) > 200 {
		f.add("buyer.name", "required", "is required (at most 200 bytes)")
	}
	if p, err := NormalizePhone(b.Phone); err != nil {
		f.nest("buyer", err)
	} else {
		b.Phone = p
	}
	switch e, err := NormalizeEmail(b.Email); {
	case b.Email == "" && slices.Contains(need, BuyerEmail):
		f.add("buyer.email", "required", "is required to deliver digital products")
	case b.Email != "" && err != nil:
		f.nest("buyer", err)
	default:
		b.Email = e
	}
	if slices.Contains(need, BuyerAddress) {
		a := b.Address
		if a == nil || strings.TrimSpace(a.Street) == "" || strings.TrimSpace(a.City) == "" ||
			strings.TrimSpace(a.PostalCode) == "" {
			f.add("buyer.address", "required", "street, city and postal code are required for physical products")
		}
	}
	return b, f.err()
}
