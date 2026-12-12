package commerce_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/krewire/krewire/commerce"
)

// TestCatalogSchemaMatchesTypes keeps the published JSON Schema in step with
// the Go types: same JSON property names and the same enum values.
func TestCatalogSchemaMatchesTypes(t *testing.T) {
	var s struct {
		Defs map[string]struct {
			Properties map[string]struct {
				Enum []string `json:"enum"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(commerce.CatalogSchema(), &s); err != nil {
		t.Fatal(err)
	}
	types := map[string]any{"product": commerce.Product{}, "variant": commerce.Variant{},
		"order_bump": commerce.OrderBump{}, "coupon": commerce.Coupon{}, "checkout_field": commerce.CheckoutField{},
		"checkout_design": commerce.CheckoutDesign{}, "success_behavior": commerce.SuccessBehavior{},
		"amount": commerce.Amount{}}
	for def, v := range types {
		var goNames, schemaNames []string
		rt := reflect.TypeOf(v)
		for i := range rt.NumField() {
			goNames = append(goNames, strings.Split(rt.Field(i).Tag.Get("json"), ",")[0])
		}
		for n := range s.Defs[def].Properties {
			schemaNames = append(schemaNames, n)
		}
		sort.Strings(goNames)
		sort.Strings(schemaNames)
		if !slices.Equal(goNames, schemaNames) {
			t.Errorf("%s: Go %v, schema %v", def, goNames, schemaNames)
		}
	}
	enums := map[string][]string{
		"product.kind":           {"physical", "digital"},
		"coupon.kind":            {"percent", "fixed"},
		"checkout_field.type":    {"text", "textarea", "number", "email", "phone", "date", "select", "radio", "checkbox"},
		"checkout_design.layout": {"summary_right", "summary_left", "no_sidebar"},
		"success_behavior.mode":  {"page", "redirect", "whatsapp"},
		"product.fee_bearer":     {"merchant", "customer"},
	}
	for path, want := range enums {
		def, prop, _ := strings.Cut(path, ".")
		if got := s.Defs[def].Properties[prop].Enum; !slices.Equal(got, want) {
			t.Errorf("%s enum = %v, want %v", path, got, want)
		}
	}
	for _, ft := range enums["checkout_field.type"] {
		f := []commerce.CheckoutField{{Key: "k", Label: "L", Type: commerce.FieldType(ft)}}
		if ft == "select" || ft == "radio" {
			f[0].Options = []string{"a"}
		}
		if err := commerce.ValidateCheckoutFields(f); err != nil {
			t.Errorf("schema type %q rejected by Go: %v", ft, err)
		}
	}
}
