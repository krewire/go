package commerce_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/krewire/krewire/commerce"
)

func TestParseAmountIDR(t *testing.T) {
	cases := []struct {
		in   string
		mode commerce.RoundingMode
		want int64
		err  bool
	}{
		{"150000", commerce.RoundExact, 150000, false},
		{"150000.00", commerce.RoundExact, 150000, false}, // provider-style zero decimals
		{"150000.50", commerce.RoundExact, 0, true},
		{"150000.50", commerce.RoundHalfUp, 150001, false},
		{"150000.50", commerce.RoundHalfEven, 150000, false},
		{"150001.50", commerce.RoundHalfEven, 150002, false},
		{"150000.99", commerce.RoundDown, 150000, false},
		{"150000.01", commerce.RoundUp, 150001, false},
		{"150000.00", commerce.RoundUp, 150000, false},
		{"-2500.1", commerce.RoundUp, -2501, false},
		{"-2500.5", commerce.RoundHalfUp, -2501, false},
		{"abc", commerce.RoundExact, 0, true},
		{"", commerce.RoundExact, 0, true},
		{"99999999999999999999", commerce.RoundExact, 0, true},
	}
	for _, c := range cases {
		got, err := commerce.ParseAmount(c.in, commerce.CurrencyIDR, c.mode)
		if (err != nil) != c.err {
			t.Fatalf("ParseAmount(%q, %d) err = %v, want err %v", c.in, c.mode, err, c.err)
		}
		if err == nil && got != commerce.IDR(c.want) {
			t.Errorf("ParseAmount(%q, %d) = %v, want %d", c.in, c.mode, got, c.want)
		}
	}
	if _, err := commerce.ParseAmount("1", commerce.CurrencyIDR, 0); err == nil {
		t.Error("unspecified rounding mode must be rejected")
	}
}

func TestRoundingModeText(t *testing.T) {
	for _, m := range []commerce.RoundingMode{commerce.RoundExact, commerce.RoundHalfUp,
		commerce.RoundHalfEven, commerce.RoundDown, commerce.RoundUp} {
		b, err := m.MarshalText()
		var back commerce.RoundingMode
		if err != nil || back.UnmarshalText(b) != nil || back != m {
			t.Errorf("round trip %v: %s, %v", m, b, err)
		}
	}
	var m commerce.RoundingMode
	if _, err := m.MarshalText(); err == nil {
		t.Error("unspecified mode must not marshal")
	}
	if err := m.UnmarshalText([]byte("nearest")); err == nil {
		t.Error("unknown mode must be rejected")
	}
}

func TestParseAmountTwoDecimals(t *testing.T) {
	cases := []struct {
		in   string
		mode commerce.RoundingMode
		want int64
	}{
		{"12.3", commerce.RoundExact, 1230},
		{"12.345", commerce.RoundHalfUp, 1235},
		{"12.345", commerce.RoundHalfEven, 1234},
		{"12.3451", commerce.RoundHalfEven, 1235},
		{"12.349", commerce.RoundDown, 1234},
		{".5", commerce.RoundExact, 50},
	}
	for _, c := range cases {
		got, err := commerce.ParseAmount(c.in, "USD", c.mode)
		if err != nil || got != commerce.NewAmount(c.want, "USD") {
			t.Errorf("ParseAmount(%q) = %v, %v; want %d", c.in, got, err, c.want)
		}
	}
	if _, err := commerce.ParseAmount("1", "XXX", commerce.RoundExact); err == nil {
		t.Error("unsupported currency must be rejected")
	}
}

func TestAmountDecimalAndFloatBridge(t *testing.T) {
	if s := commerce.NewAmount(1230, "USD").String(); s != "12.30 USD" {
		t.Errorf("String() = %q", s)
	}
	if s := commerce.NewAmount(-5, "USD").Decimal(); s != "-0.05" {
		t.Errorf("Decimal() = %q", s)
	}
	if s := commerce.IDR(150000).Decimal(); s != "150000" {
		t.Errorf("Decimal() = %q", s)
	}
	// 0.29 is 0.28999… in binary; the bridge must still yield 29 cents exactly.
	a, err := commerce.AmountFromFloat(0.29, "USD", commerce.RoundExact)
	if err != nil || a.Minor != 29 {
		t.Fatalf("AmountFromFloat(0.29) = %v, %v", a, err)
	}
	if _, err := commerce.AmountFromFloat(1500.5, commerce.CurrencyIDR, commerce.RoundExact); err == nil {
		t.Error("fractional rupiah must be rejected under RoundExact")
	}
	if a, _ := commerce.AmountFromFloat(1500.5, commerce.CurrencyIDR, commerce.RoundHalfUp); a.Minor != 1501 {
		t.Errorf("half-up IDR = %v", a)
	}
	if f := commerce.NewAmount(1999, "USD").Float64(); f != 19.99 {
		t.Errorf("Float64() = %v", f)
	}
}

func TestResolveAmountPrefersAmount(t *testing.T) {
	legacy := commerce.PaymentRequest{GrossAmount: 150000}
	if a, err := legacy.ResolveAmount(commerce.RoundExact); err != nil || a != commerce.IDR(150000) {
		t.Fatalf("legacy resolve = %v, %v", a, err)
	}
	both := commerce.PaymentRequest{GrossAmount: 10, Amount: commerce.IDR(20)}
	if _, err := both.ResolveAmount(commerce.RoundExact); err == nil {
		t.Fatal("conflicting GrossAmount and Amount must be rejected")
	}
	item := commerce.ItemDetail{ID: "a", UnitPrice: commerce.NewAmount(250, "USD")}
	if a, err := item.ResolveUnitPrice("USD", commerce.RoundExact); err != nil || a.Minor != 250 {
		t.Fatalf("unit price = %v, %v", a, err)
	}
	b, _ := json.Marshal(commerce.IDR(5))
	if string(b) != `{"minor":5,"currency":"IDR"}` {
		t.Errorf("json = %s", b)
	}
}

// TestNoFloatInNewMoneyAPI keeps float64 out of every new monetary API.
// legacy.go is the single, documented float64 bridge; commerce.go and the
// provider adapters keep their deprecated float64 fields for compatibility.
func TestNoFloatInNewMoneyAPI(t *testing.T) {
	legacy := map[string]bool{"legacy.go": true, "commerce.go": true, "midtrans.go": true}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for path, f := range pkgs["commerce"].Files {
		if legacy[path] {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && (id.Name == "float64" || id.Name == "float32") {
				t.Errorf("%s: float type in new money API", fset.Position(id.Pos()))
			}
			return true
		})
	}
}
