package money_test

import (
	"encoding/json"
	"errors"
	"testing"

	"pkg.krewire.com/go/core/money"
)

func TestMoneyArithmeticAndMismatch(t *testing.T) {
	a := money.New(1050, "usd")
	b := money.New(250, "USD")

	sum, err := a.Add(b)
	if err != nil || sum.Amount != 1300 || sum.Currency != "USD" {
		t.Fatalf("Add = (%v, %v)", sum, err)
	}
	diff, err := a.Sub(b)
	if err != nil || diff.Amount != 800 {
		t.Fatalf("Sub = (%v, %v)", diff, err)
	}
	if _, err := a.Add(money.New(100, "IDR")); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("expected ErrCurrencyMismatch, got %v", err)
	}
	if got := a.Mul(3).Format(2); got != "USD 31.50" {
		t.Fatalf("Format(2) = %q, want USD 31.50", got)
	}
	if got := money.New(-50, "EUR").Format(2); got != "EUR -0.50" {
		t.Fatalf("negative Format(2) = %q, want EUR -0.50", got)
	}
	if got := money.New(150000, "idr").Format(0); got != "IDR 150000" {
		t.Fatalf("Format(0) = %q, want IDR 150000", got)
	}
}

func TestMoneyAllocateConservesTotal(t *testing.T) {
	m := money.New(100, "USD")
	parts, err := m.Allocate(3)
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	var total int64
	for _, p := range parts {
		total += p.Amount
	}
	if total != 100 || parts[0].Amount != 34 || parts[1].Amount != 33 || parts[2].Amount != 33 {
		t.Fatalf("unexpected allocation: %+v (total=%d)", parts, total)
	}

	raw, err := json.Marshal(money.New(500, "eur"))
	if err != nil {
		t.Fatal(err)
	}
	var back money.Money
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Amount != 500 || back.Currency != "EUR" {
		t.Fatalf("roundtrip = %+v", back)
	}
}
