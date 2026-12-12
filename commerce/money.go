package commerce

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/krewire/krewire/errs"
)

// Currency is an upper-case ISO 4217 alphabetic currency code such as "IDR".
type Currency string

// CurrencyIDR is the Indonesian rupiah, the default currency of the package.
const CurrencyIDR Currency = "IDR"

// currencyExponents lists how many decimal places of a currency's minor unit
// Krewire accepts. IDR is treated as having no minor unit (integer rupiah):
// sen are not in circulation and EPIC #833 fixes money as integer rupiah, even
// though the ISO 4217 table lists an exponent of 2.
var currencyExponents = map[Currency]int{
	"IDR": 0, "JPY": 0, "KRW": 0, "VND": 0,
	"USD": 2, "EUR": 2, "GBP": 2, "AUD": 2, "SGD": 2, "MYR": 2,
	"THB": 2, "PHP": 2, "CNY": 2, "HKD": 2, "INR": 2,
	"BHD": 3, "KWD": 3,
}

// Exponent returns the number of decimal places of the currency's minor unit.
// The second result is false when the currency is not supported.
func (c Currency) Exponent() (int, bool) {
	e, ok := currencyExponents[c]
	return e, ok
}

// Validate reports whether c is a supported currency code.
func (c Currency) Validate() error {
	if _, ok := c.Exponent(); !ok {
		return errs.UsageError(fmt.Sprintf("unsupported currency %q", string(c)))
	}
	return nil
}

// Amount is a monetary value as an integer number of minor units of Currency
// (rupiah for IDR, cents for USD). It never uses floating point.
type Amount struct {
	Minor    int64    `json:"minor"`
	Currency Currency `json:"currency"`
}

// NewAmount returns an Amount of minor units in currency c.
func NewAmount(minor int64, c Currency) Amount {
	return Amount{Minor: minor, Currency: c}
}

// IDR returns an Amount of whole rupiah.
func IDR(rupiah int64) Amount {
	return Amount{Minor: rupiah, Currency: CurrencyIDR}
}

// IsZero reports whether the Amount is unset (no minor units and no currency).
func (a Amount) IsZero() bool {
	return a == Amount{}
}

// Validate checks that the currency is supported.
func (a Amount) Validate() error {
	return a.Currency.Validate()
}

// Equal reports whether a and b have the same minor units and currency.
func (a Amount) Equal(b Amount) bool {
	return a == b
}

// Decimal formats the amount in major units without rounding, e.g. "150000"
// for IDR 150000 and "12.30" for USD 1230 minor units.
func (a Amount) Decimal() string {
	exp, ok := a.Currency.Exponent()
	if !ok || exp == 0 {
		return strconv.FormatInt(a.Minor, 10)
	}
	neg := a.Minor < 0
	u := uint64(a.Minor)
	if neg {
		u = -u
	}
	digits := strconv.FormatUint(u, 10)
	if len(digits) <= exp {
		digits = strings.Repeat("0", exp-len(digits)+1) + digits
	}
	s := digits[:len(digits)-exp] + "." + digits[len(digits)-exp:]
	if neg {
		s = "-" + s
	}
	return s
}

// String formats the amount as "<decimal> <currency>", e.g. "12.30 USD".
func (a Amount) String() string {
	return a.Decimal() + " " + string(a.Currency)
}

// RoundingMode selects how a value with more precision than the currency's
// minor unit is reduced. The zero value is invalid so callers must choose.
type RoundingMode int

const (
	roundUnspecified RoundingMode = iota
	// RoundExact rejects any value that does not fit the minor unit exactly.
	RoundExact
	// RoundHalfUp rounds to the nearest minor unit, ties away from zero.
	RoundHalfUp
	// RoundHalfEven rounds to the nearest minor unit, ties to the even unit.
	RoundHalfEven
	// RoundDown truncates toward zero.
	RoundDown
	// RoundUp rounds away from zero (ceiling for positive values).
	RoundUp
)

var roundingNames = [...]string{"", "exact", "half-up", "half-even", "down", "up"}

// String returns the configuration name of the mode, e.g. "half-up".
func (m RoundingMode) String() string {
	if m.valid() {
		return roundingNames[m]
	}
	return "unspecified"
}

func (m RoundingMode) valid() bool { return m > roundUnspecified && m <= RoundUp }

// MarshalText encodes the mode by name so configuration stays readable.
func (m RoundingMode) MarshalText() ([]byte, error) {
	if !m.valid() {
		return nil, errs.UsageError("rounding mode must be set explicitly")
	}
	return []byte(m.String()), nil
}

// UnmarshalText decodes "exact", "half-up", "half-even", "down" or "up".
func (m *RoundingMode) UnmarshalText(b []byte) error {
	for i, n := range roundingNames {
		if i > 0 && n == string(b) {
			*m = RoundingMode(i)
			return nil
		}
	}
	return errs.UsageError(fmt.Sprintf("unknown rounding mode %q", string(b)))
}

// ParseAmount parses a decimal major-unit string such as "150000.00" into an
// Amount. Extra fractional digits are rounded with mode; RoundExact accepts
// them only when they are zeros.
func ParseAmount(s string, c Currency, mode RoundingMode) (Amount, error) {
	exp, ok := c.Exponent()
	if !ok {
		return Amount{}, c.Validate()
	}
	if !mode.valid() {
		return Amount{}, errs.UsageError("rounding mode must be set explicitly")
	}
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	intPart, frac, _ := strings.Cut(s, ".")
	if intPart == "" && frac == "" || !allDigits(intPart) || !allDigits(frac) {
		return Amount{}, errs.UsageError(fmt.Sprintf("invalid decimal amount %q", s))
	}
	kept, rest := frac, ""
	if len(frac) > exp {
		kept, rest = frac[:exp], frac[exp:]
	}
	kept += strings.Repeat("0", exp-len(kept))
	var minor int64
	if digits := strings.TrimLeft(intPart+kept, "0"); digits != "" {
		v, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return Amount{}, errs.UsageError(fmt.Sprintf("amount %q overflows int64 minor units", s))
		}
		minor = v
	}
	if up, err := roundUp(minor, rest, mode); err != nil {
		return Amount{}, errs.UsageError(fmt.Sprintf("amount %q: %v", s, err))
	} else if up {
		if minor == math.MaxInt64 {
			return Amount{}, errs.UsageError(fmt.Sprintf("amount %q overflows int64 minor units", s))
		}
		minor++
	}
	if neg {
		minor = -minor
	}
	return Amount{Minor: minor, Currency: c}, nil
}

// roundUp reports whether the magnitude must grow by one minor unit given the
// discarded digits rest.
func roundUp(minor int64, rest string, mode RoundingMode) (bool, error) {
	if strings.Trim(rest, "0") == "" {
		return false, nil
	}
	switch mode {
	case RoundExact:
		return false, fmt.Errorf("more precision than the currency's minor unit")
	case RoundDown:
		return false, nil
	case RoundUp:
		return true, nil
	case RoundHalfUp:
		return rest[0] >= '5', nil
	default: // RoundHalfEven
		if rest[0] != '5' {
			return rest[0] > '5', nil
		}
		if strings.Trim(rest[1:], "0") != "" {
			return true, nil
		}
		return minor%2 == 1, nil
	}
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
