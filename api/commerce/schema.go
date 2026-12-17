package commerce

import (
	_ "embed"
	"slices"
)

//go:embed schema/catalog.schema.json
var catalogSchema []byte

// CatalogSchema returns the JSON Schema (draft 2020-12) of the catalog types.
// Its root validates a Product; $defs holds "product", "variant",
// "order_bump", "coupon", "checkout_field", "checkout_design",
// "success_behavior" and "amount", so an agent can generate catalog data and
// check it before calling the Validate methods and saving it.
func CatalogSchema() []byte { return slices.Clone(catalogSchema) }
