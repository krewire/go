package commerce

import (
	"fmt"
	"net/mail"
	"strings"
)

// DefaultPhoneCountryCode is the calling code NormalizePhone assumes for
// national numbers written with a leading 0 (Indonesia).
const DefaultPhoneCountryCode = "62"

// NormalizePhone returns raw in E.164 form ("+6281234567890"). It accepts
// spaces, dashes, dots and parentheses, an optional leading "+" or "00", and
// national numbers with a leading 0, which get DefaultPhoneCountryCode.
// Indonesian references: "0812-3456-7890", "62 812 3456 7890" and
// "+62812-3456-7890" all become "+6281234567890". Anything else, including
// letters, a 0 after the country code or a wrong length, is rejected with a
// *ValidationError on field "phone".
func NormalizePhone(raw string) (string, error) {
	return NormalizePhoneIn(raw, DefaultPhoneCountryCode)
}

// NormalizePhoneIn is NormalizePhone with an explicit calling code for
// national numbers.
func NormalizePhoneIn(raw, countryCode string) (string, error) {
	bad := func(msg string) (string, error) {
		var f fieldErrs
		f.add("phone", "invalid", msg)
		return "", f.err()
	}
	s := strings.TrimSpace(raw)
	intl := strings.HasPrefix(s, "+")
	s = strings.TrimPrefix(s, "+")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
		default:
			return bad(fmt.Sprintf("unexpected character %q", r))
		}
	}
	d := b.String()
	switch {
	case intl:
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = countryCode + d[1:]
	case strings.HasPrefix(d, countryCode):
	default:
		return bad("use a national number starting with 0 or an international number with its country code")
	}
	if d == "" || d[0] == '0' {
		return bad("the country code must not start with 0")
	}
	if strings.HasPrefix(d, "62") {
		// Indonesian national significant numbers: 8-12 digits, no trunk 0.
		if n := len(d) - 2; n < 8 || n > 12 || d[2] == '0' {
			return bad("an Indonesian number has 8-12 digits after +62 and no 0 after the country code")
		}
	} else if len(d) < 8 || len(d) > 15 {
		return bad("an international number has 8-15 digits")
	}
	return "+" + d, nil
}

// NormalizeEmail trims and lower-cases an email address and checks that it is
// a bare address (no display name).
func NormalizeEmail(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" {
		var f fieldErrs
		f.add("email", "invalid", "must be an email address such as name@example.com")
		return "", f.err()
	}
	return s, nil
}
