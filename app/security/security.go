// Package security composes pkg.krewire.com/go/security/auth and
// pkg.krewire.com/go/security/validation into ready-to-use guards and request validators
// for Krewire Framework applications.
package security

import (
	"encoding/json"
	"net/http"

	"pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/validation"
)

// JWTGuard returns an HTTP middleware verifying Bearer JWT tokens using secret.
func JWTGuard(secret []byte, opts ...func(*auth.JWTOptions)) func(http.Handler) http.Handler {
	return auth.JWTAuth(secret, opts...)
}

// BasicGuard returns an HTTP Basic Auth middleware.
func BasicGuard(realm string, verify auth.BasicVerifier) func(http.Handler) http.Handler {
	return auth.BasicAuth(realm, verify)
}

// ValidateStruct validates struct fields using pkg.krewire.com/go/security/validation tags.
func ValidateStruct(v any) error {
	return validation.Struct(v)
}

// ValidateMap validates a map payload against validation rules.
func ValidateMap(data map[string]any, rules map[string]string) error {
	return validation.Map(data, rules)
}

// DecodeAndValidate decodes a JSON request body into dst and validates it with ValidateStruct.
func DecodeAndValidate(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return err
	}
	return validation.Struct(dst)
}
