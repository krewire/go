package validation

import (
	"errors"
	"testing"
)

func TestMapValidation(t *testing.T) {
	rulesMap := map[string]string{
		"email": "required,email",
		"name":  "required,min=3",
	}

	if err := Map(map[string]any{"email": "ada@example.com", "name": "Ada"}, rulesMap); err != nil {
		t.Fatalf("expected valid map, got %v", err)
	}

	err := Map(map[string]any{"email": "bad-email", "name": "Al"}, rulesMap)
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 2 {
		t.Fatalf("expected 2 validation errors, got %v", err)
	}
}
