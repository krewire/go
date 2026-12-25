// Package money provides exact integer minor-unit currency arithmetic
// avoiding floating-point rounding bugs.
package money

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrCurrencyMismatch is returned when operating on Money values with different currencies.
var ErrCurrencyMismatch = errors.New("money: currency mismatch")

// Money represents a monetary amount in its currency's smallest indivisible unit
// (for example, cents for USD or rupiah for IDR).
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// New constructs a Money value with an upper-cased ISO currency code.
func New(amount int64, currency string) Money {
	return Money{
		Amount:   amount,
		Currency: strings.ToUpper(strings.TrimSpace(currency)),
	}
}

// IsZero reports whether the amount is zero.
func (m Money) IsZero() bool { return m.Amount == 0 }

// IsPositive reports whether the amount is strictly greater than zero.
func (m Money) IsPositive() bool { return m.Amount > 0 }

// IsNegative reports whether the amount is strictly less than zero.
func (m Money) IsNegative() bool { return m.Amount < 0 }

// Neg returns a Money value with negated amount.
func (m Money) Neg() Money { return Money{Amount: -m.Amount, Currency: m.Currency} }

// Abs returns a Money value with non-negative amount.
func (m Money) Abs() Money {
	if m.Amount < 0 {
		return m.Neg()
	}
	return m
}

// Add returns m + other, failing on currency mismatch.
func (m Money) Add(other Money) (Money, error) {
	if m.Currency != other.Currency {
		return Money{}, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.Currency, other.Currency)
	}
	return Money{Amount: m.Amount + other.Amount, Currency: m.Currency}, nil
}

// Sub returns m - other, failing on currency mismatch.
func (m Money) Sub(other Money) (Money, error) {
	if m.Currency != other.Currency {
		return Money{}, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.Currency, other.Currency)
	}
	return Money{Amount: m.Amount - other.Amount, Currency: m.Currency}, nil
}

// Mul multiplies the minor-unit amount by an integer factor.
func (m Money) Mul(factor int64) Money {
	return Money{Amount: m.Amount * factor, Currency: m.Currency}
}

// Allocate splits m across n parts as evenly as possible without losing or
// creating any minor unit. Remainder units are assigned one by one from index 0.
func (m Money) Allocate(n int) ([]Money, error) {
	if n <= 0 {
		return nil, errors.New("money: allocation parts must be positive")
	}
	out := make([]Money, n)
	base := m.Amount / int64(n)
	rem := m.Amount % int64(n)
	step := int64(1)
	if rem < 0 {
		step = -1
		rem = -rem
	}
	for i := 0; i < n; i++ {
		amt := base
		if int64(i) < rem {
			amt += step
		}
		out[i] = Money{Amount: amt, Currency: m.Currency}
	}
	return out, nil
}

// Format formats m with the specified number of minor-unit decimal places
// (e.g., 2 for USD/EUR, 0 for IDR/JPY).
func (m Money) Format(decimals int) string {
	if decimals <= 0 {
		return fmt.Sprintf("%s %d", m.Currency, m.Amount)
	}
	scale := int64(1)
	for i := 0; i < decimals; i++ {
		scale *= 10
	}
	neg := m.Amount < 0
	amt := m.Amount
	if neg {
		amt = -amt
	}
	whole := amt / scale
	frac := amt % scale
	sign := ""
	if neg {
		sign = "-"
	}
	return fmt.Sprintf("%s %s%d.%0*d", m.Currency, sign, whole, decimals, frac)
}

// String implements fmt.Stringer using minor-unit integer output.
func (m Money) String() string {
	return fmt.Sprintf("%d %s", m.Amount, m.Currency)
}

// UnmarshalJSON normalizes the currency code to uppercase.
func (m *Money) UnmarshalJSON(data []byte) error {
	var raw struct {
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*m = New(raw.Amount, raw.Currency)
	return nil
}
