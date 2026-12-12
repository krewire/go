package commerce

import (
	"fmt"
	"math"
	"strconv"

	"github.com/krewire/krewire/errs"
)

// This file holds the only float64 entry points of the money API. They bridge
// the deprecated float64 fields (PaymentRequest.GrossAmount, ItemDetail.Price,
// WebhookEvent.GrossAmount) to Amount with an explicit RoundingMode.

// AmountFromFloat converts a legacy float64 major-unit value to an Amount.
// The float is first rendered as its shortest exact decimal (so 0.29 becomes
// "0.29", not 0.28999…), then rounded to the currency's minor unit with mode.
func AmountFromFloat(v float64, c Currency, mode RoundingMode) (Amount, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return Amount{}, errs.UsageError("amount must be a finite number")
	}
	return ParseAmount(strconv.FormatFloat(v, 'f', -1, 64), c, mode)
}

// Float64 returns the amount in major units as a float64 for legacy fields.
// Deprecated APIs only: the result can be inexact for very large values.
func (a Amount) Float64() float64 {
	f, _ := strconv.ParseFloat(a.Decimal(), 64)
	return f
}

// currencyOrDefault returns c, or IDR when c is empty.
func currencyOrDefault(c string) Currency {
	if c == "" {
		return CurrencyIDR
	}
	return Currency(c)
}

// ResolveAmount returns the order total as an Amount. It prefers Amount and
// falls back to the deprecated GrossAmount (converted with mode) in Currency,
// defaulting to IDR. Setting both to different values is a usage error.
func (r PaymentRequest) ResolveAmount(mode RoundingMode) (Amount, error) {
	return resolveLegacy(r.Amount, r.GrossAmount, currencyOrDefault(r.Currency), mode, "gross_amount")
}

// ResolveUnitPrice returns the item's unit price as an Amount, preferring
// UnitPrice over the deprecated Price (converted with mode in currency c).
func (i ItemDetail) ResolveUnitPrice(c Currency, mode RoundingMode) (Amount, error) {
	return resolveLegacy(i.UnitPrice, i.Price, c, mode, "item "+i.ID+" price")
}

func resolveLegacy(a Amount, legacy float64, c Currency, mode RoundingMode, field string) (Amount, error) {
	if a.IsZero() {
		return AmountFromFloat(legacy, c, mode)
	}
	if err := a.Validate(); err != nil {
		return Amount{}, err
	}
	if legacy != 0 {
		conv, err := AmountFromFloat(legacy, a.Currency, mode)
		if err != nil || conv != a {
			return Amount{}, errs.UsageError(fmt.Sprintf("%s: deprecated float field disagrees with Amount %s", field, a))
		}
	}
	return a, nil
}
