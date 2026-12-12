package commerce_test

import (
	"errors"
	"testing"

	"github.com/krewire/krewire/commerce"
)

func TestNormalizePhone(t *testing.T) {
	cases := []struct{ in, want string }{
		{"081234567890", "+6281234567890"},
		{"0812-3456-7890", "+6281234567890"},
		{"0812 3456 7890", "+6281234567890"},
		{"+6281234567890", "+6281234567890"},
		{"+62 812-3456-7890", "+6281234567890"},
		{"6281234567890", "+6281234567890"},
		{"62 812 3456 7890", "+6281234567890"},
		{"(021) 555-1234", "+62215551234"},
		{"00 65 6123 4567", "+6561234567"},
		{"+1 415 555 0100", "+14155550100"},
		{"0812", ""},             // too short
		{"+620812345678", ""},    // trunk 0 after the country code
		{"0812345678901234", ""}, // too long
		{"81234567890", ""},      // ambiguous, no 0 or country code
		{"0812abc4567", ""},
		{"", ""},
		{"+0812345678", ""},
	}
	for _, c := range cases {
		got, err := commerce.NormalizePhone(c.in)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
		if err != nil && !errors.Is(err, commerce.ErrValidation) {
			t.Errorf("%q: error must be ErrValidation: %v", c.in, err)
		}
	}
}
