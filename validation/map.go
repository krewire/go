package validation

import (
	"reflect"
	"sort"
	"strings"
)

// Map validates a map of input values against a map of field -> rule-tag strings,
// providing Laravel-style map validation while sharing the exact same rule engine
// as Struct and Field.
func Map(data map[string]any, rulesMap map[string]string) error {
	if len(rulesMap) == 0 {
		return nil
	}
	// Sort keys for deterministic error ordering.
	keys := make([]string, 0, len(rulesMap))
	for k := range rulesMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var errs []FieldError
	for _, field := range keys {
		tag := strings.TrimSpace(rulesMap[field])
		if tag == "" {
			continue
		}
		var val any
		if data != nil {
			val = data[field]
		}
		var rv reflect.Value
		if val != nil {
			rv, _ = effective(reflect.ValueOf(val))
		}
		fe, err := applyRules(field, rv, tag)
		if err != nil {
			return err
		}
		if fe != nil {
			errs = append(errs, *fe)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return &ValidationError{Fields: errs}
}
