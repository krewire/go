package rules

import (
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

var (
	uuidRe     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	slugRe     = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	alphaRe    = regexp.MustCompile(`^[a-zA-Z]+$`)
	alphanumRe = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
)

// EvalURL evaluates the 'url' rule: requires an http or https URL with a non-empty host.
func EvalURL(arg string, v reflect.Value) (bool, error) {
	if v.Kind() != reflect.String {
		return false, fmt.Errorf("rule \"url\" requires a string, got %s", v.Kind())
	}
	raw := strings.TrimSpace(v.String())
	if raw == "" {
		return true, nil
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return true, nil
	}
	return false, nil
}

// EvalUUID evaluates the 'uuid' rule: canonical 8-4-4-4-12 hexadecimal UUID.
func EvalUUID(arg string, v reflect.Value) (bool, error) {
	if v.Kind() != reflect.String {
		return false, fmt.Errorf("rule \"uuid\" requires a string, got %s", v.Kind())
	}
	return !uuidRe.MatchString(strings.TrimSpace(v.String())), nil
}

// EvalSlug evaluates the 'slug' rule: lowercase alphanumeric words joined by single hyphens.
func EvalSlug(arg string, v reflect.Value) (bool, error) {
	if v.Kind() != reflect.String {
		return false, fmt.Errorf("rule \"slug\" requires a string, got %s", v.Kind())
	}
	return !slugRe.MatchString(v.String()), nil
}

// EvalAlpha evaluates the 'alpha' rule: ASCII letters only.
func EvalAlpha(arg string, v reflect.Value) (bool, error) {
	if v.Kind() != reflect.String {
		return false, fmt.Errorf("rule \"alpha\" requires a string, got %s", v.Kind())
	}
	return !alphaRe.MatchString(v.String()), nil
}

// EvalAlphanum evaluates the 'alphanum' rule: ASCII letters and digits only.
func EvalAlphanum(arg string, v reflect.Value) (bool, error) {
	if v.Kind() != reflect.String {
		return false, fmt.Errorf("rule \"alphanum\" requires a string, got %s", v.Kind())
	}
	return !alphanumRe.MatchString(v.String()), nil
}

// EvalNumeric evaluates the 'numeric' rule: valid numeric string or numeric kind.
func EvalNumeric(arg string, v reflect.Value) (bool, error) {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return false, nil
	case reflect.String:
		s := strings.TrimSpace(v.String())
		if s == "" {
			return true, nil
		}
		_, err := strconv.ParseFloat(s, 64)
		return err != nil, nil
	default:
		return false, fmt.Errorf("rule \"numeric\" requires a string or number, got %s", v.Kind())
	}
}

// EvalIP evaluates the 'ip' rule: valid IPv4 or IPv6 address.
func EvalIP(arg string, v reflect.Value) (bool, error) {
	if v.Kind() != reflect.String {
		return false, fmt.Errorf("rule \"ip\" requires a string, got %s", v.Kind())
	}
	_, err := netip.ParseAddr(strings.TrimSpace(v.String()))
	return err != nil, nil
}

// EvalGT evaluates the 'gt' rule: numeric value strictly greater than arg.
func EvalGT(arg string, v reflect.Value) (bool, error) {
	want, got, err := compareNumeric(arg, v, "gt")
	if err != nil {
		return false, err
	}
	return got <= want, nil
}

// EvalLT evaluates the 'lt' rule: numeric value strictly less than arg.
func EvalLT(arg string, v reflect.Value) (bool, error) {
	want, got, err := compareNumeric(arg, v, "lt")
	if err != nil {
		return false, err
	}
	return got >= want, nil
}

// EvalGTE evaluates the 'gte' rule: numeric value >= arg.
func EvalGTE(arg string, v reflect.Value) (bool, error) {
	want, got, err := compareNumeric(arg, v, "gte")
	if err != nil {
		return false, err
	}
	return got < want, nil
}

// EvalLTE evaluates the 'lte' rule: numeric value <= arg.
func EvalLTE(arg string, v reflect.Value) (bool, error) {
	want, got, err := compareNumeric(arg, v, "lte")
	if err != nil {
		return false, err
	}
	return got > want, nil
}

func compareNumeric(arg string, v reflect.Value, name string) (want, got float64, err error) {
	want, err = strconv.ParseFloat(strings.TrimSpace(arg), 64)
	if err != nil {
		return 0, 0, fmt.Errorf("rule %q: invalid bound %q", name, arg)
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		got = float64(v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		got = float64(v.Uint())
	case reflect.Float32, reflect.Float64:
		got = v.Float()
	default:
		return 0, 0, fmt.Errorf("rule %q requires a number, got %s", name, v.Kind())
	}
	return want, got, nil
}
