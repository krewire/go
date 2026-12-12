package commerce_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/krewire/krewire/commerce"
)

func physical() commerce.Product {
	return commerce.Product{ID: "kaos", Name: "Kaos", Kind: commerce.ProductPhysical, Price: commerce.IDR(100000),
		WeightGrams: 250}
}

func digital() commerce.Product {
	return commerce.Product{ID: "ebook", Name: "E-book", Kind: commerce.ProductDigital, Price: commerce.IDR(50000)}
}

// fieldCodes returns "field=code" pairs of a validation error.
func fieldCodes(t *testing.T, err error) []string {
	t.Helper()
	if err == nil {
		return nil
	}
	var ve *commerce.ValidationError
	if !errors.As(err, &ve) || !errors.Is(err, commerce.ErrValidation) {
		t.Fatalf("want *ValidationError matching ErrValidation, got %T %v", err, err)
	}
	var out []string
	for _, f := range ve.Fields {
		out = append(out, f.Field+"="+f.Code)
	}
	return out
}

func TestProductValidation(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*commerce.Product)
		base func() commerce.Product
		want []string
	}{
		{"physical ok", func(*commerce.Product) {}, physical, nil},
		{"digital ok without weight", func(*commerce.Product) {}, digital, nil},
		{"physical needs weight", func(p *commerce.Product) { p.WeightGrams = 0 }, physical, []string{"weight_grams=required"}},
		{"unknown kind", func(p *commerce.Product) { p.Kind = "service" }, physical, []string{"kind=invalid"}},
		{"zero price", func(p *commerce.Product) { p.Price = commerce.IDR(0) }, digital, []string{"price=invalid"}},
		{"bump price must be above zero", func(p *commerce.Product) {
			p.Bumps = []commerce.OrderBump{{ID: "b1", Name: "Gift wrap", Price: commerce.IDR(0)}}
		}, physical, []string{"bumps[0].price=invalid"}},
		{"duplicate variant", func(p *commerce.Product) {
			p.Variants = []commerce.Variant{{ID: "m", Name: "M"}, {ID: "m", Name: "M2"}}
		}, physical, []string{"variants[1].id=duplicate"}},
		{"variant in other currency", func(p *commerce.Product) {
			p.Variants = []commerce.Variant{{ID: "m", Name: "M", Price: commerce.NewAmount(500, "USD")}}
		}, physical, []string{"variants[0].price=invalid"}},
		{"digital delivery must be https", func(p *commerce.Product) { p.DeliveryURL = "javascript:alert(1)" },
			digital, []string{"delivery_url=invalid"}},
		{"nested design", func(p *commerce.Product) {
			p.Design = &commerce.CheckoutDesign{Layout: "top", PrimaryColor: "red"}
		}, digital, []string{"design.layout=invalid", "design.primary_color=invalid"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := c.base()
			c.mod(&p)
			if got := fieldCodes(t, p.Validate()); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestRequiredBuyerFields(t *testing.T) {
	if got := commerce.RequiredBuyerFields(commerce.ProductDigital); slices.Contains(got, commerce.BuyerAddress) {
		t.Errorf("digital requires address: %v", got)
	}
	if got := commerce.RequiredBuyerFields(commerce.ProductDigital, commerce.ProductPhysical); !slices.Contains(got, commerce.BuyerAddress) || !slices.Contains(got, commerce.BuyerEmail) {
		t.Errorf("mixed cart fields = %v", got)
	}
}

func TestCouponValidation(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		c    commerce.Coupon
		want []string
	}{
		{commerce.Coupon{Code: "HEMAT10", Kind: commerce.CouponPercent, PercentBPS: 1000}, nil},
		{commerce.Coupon{Code: "X", Kind: commerce.CouponPercent, PercentBPS: 10001}, []string{"percent_bps=invalid"}},
		{commerce.Coupon{Code: "X", Kind: commerce.CouponFixed}, []string{"amount=invalid"}},
		{commerce.Coupon{Code: "X", Kind: "bogo"}, []string{"kind=invalid"}},
		{commerce.Coupon{Code: "X", Kind: commerce.CouponFixed, Amount: commerce.IDR(1), StartsAt: now, EndsAt: now},
			[]string{"ends_at=invalid"}},
		{commerce.Coupon{Code: "", Kind: commerce.CouponFixed, Amount: commerce.IDR(1), MaxUses: -1},
			[]string{"code=invalid", "max_uses=invalid"}},
	}
	for _, c := range cases {
		if got := fieldCodes(t, c.c.Validate()); !slices.Equal(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.c, got, c.want)
		}
	}
}

func TestCheckoutFieldValidation(t *testing.T) {
	fields := []commerce.CheckoutField{
		{Key: "size_note", Label: "Note", Type: commerce.FieldText},
		{Key: "size_note", Label: "Again", Type: commerce.FieldText},
		{Key: "colour", Label: "Colour", Type: "colour-picker"},
		{Key: "city", Label: "City", Type: commerce.FieldSelect},
		{Key: "Bad Key", Label: "x", Type: commerce.FieldText},
	}
	want := []string{"[1].key=duplicate", "[2].type=unknown", "[3].options=required", "[4].key=invalid"}
	if got := fieldCodes(t, commerce.ValidateCheckoutFields(fields)); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestValidateRedirectURL(t *testing.T) {
	cases := []struct {
		url     string
		allowed []string
		ok      bool
	}{
		{"https://shop.example/thanks", nil, true},
		{"javascript:alert(1)", nil, false},
		{"JavaScript:alert(1)", []string{"javascript", "https"}, false},
		{"data:text/html,<script>", []string{"data"}, false},
		{"http://shop.example/", nil, false},
		{"http://shop.example/", []string{"https", "http"}, true},
		{"myapp://done", []string{"myapp"}, true},
		{"ftp://shop.example/", nil, false},
		{"//evil.example/", nil, false},
		{"/relative", nil, false},
		{"https://user:pw@shop.example/", nil, false},
		{" https://shop.example/", nil, false},
		{"https://shop.example/\njs", nil, false},
	}
	for _, c := range cases {
		if err := commerce.ValidateRedirectURL(c.url, c.allowed); (err == nil) != c.ok {
			t.Errorf("%q %v: err=%v, want ok=%v", c.url, c.allowed, err, c.ok)
		}
	}
	s := commerce.SuccessBehavior{Mode: commerce.SuccessRedirect, RedirectURL: "javascript:alert(1)"}
	if got := fieldCodes(t, s.Validate(nil)); !slices.Equal(got, []string{"redirect_url=invalid"}) {
		t.Errorf("success redirect: %v", got)
	}
}

func TestSuccessBehaviorAndTemplates(t *testing.T) {
	ok := []commerce.SuccessBehavior{
		{Mode: commerce.SuccessPage, Headline: "Terima kasih {{buyer_first_name}}!", VideoURL: "https://v.example/1"},
		{Mode: commerce.SuccessWhatsApp, WhatsAppPhone: "+6281234567890", WhatsAppText: "Halo, pesanan { order_id }"},
	}
	for _, s := range ok {
		if err := s.Validate(nil); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	bad := commerce.SuccessBehavior{Mode: commerce.SuccessWhatsApp, WhatsAppPhone: "0812", Headline: "Hi {{password}}"}
	want := []string{"headline=unknown_variable", "whatsapp_phone=invalid"}
	if got := fieldCodes(t, bad.Validate(nil)); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	vars := map[string]string{"buyer_name": "Siti", "password": "secret"}
	a := commerce.RenderTemplate("Hello {{buyer_name}}", vars)
	b := commerce.RenderTemplate("Hello { buyer_name }", vars)
	if a != "Hello Siti" || a != b {
		t.Errorf("render: %q vs %q", a, b)
	}
	if got := commerce.RenderTemplate("{{password}} {{order_id}}", vars); got != "{{password}} {{order_id}}" {
		t.Errorf("unknown or missing variables must stay literal, got %q", got)
	}
}
