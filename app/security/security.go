package security

import (
	"context"
	"encoding/json"
	"net/http"

	apphttp "pkg.krewire.com/go/app/http"
	sec "pkg.krewire.com/go/security"
	"pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/validation"
)

// DTO marks a Data Transfer Object capable of self-validation.
type DTO interface {
	Validate() error
}

// Validatable is an alias for DTO.
type Validatable = apphttp.Validatable

// Authorization policy contracts re-exported from pkg.krewire.com/go/security.
type (
	Policy[T any]     = sec.Policy[T]
	PolicyFunc[T any] = sec.PolicyFunc[T]
	Gate              = sec.Gate
	PolicyGate        = sec.PolicyGate
)

var (
	ErrForbidden = sec.ErrForbidden
	NewGate      = sec.NewGate
)

// RegisterPolicy binds a typed Policy[T] onto gate.
func RegisterPolicy[T any](g *PolicyGate, p Policy[T]) {
	sec.RegisterPolicy[T](g, p)
}

// Authorize checks whether subject may perform action on resource through gate.
func Authorize(ctx context.Context, g Gate, subject any, action string, resource any) error {
	return sec.Authorize(ctx, g, subject, action, resource)
}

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

// ValidateDTO validates struct tags and, if dto implements DTO, invokes dto.Validate().
func ValidateDTO(dto any) error {
	if err := validation.Struct(dto); err != nil {
		return err
	}
	if v, ok := dto.(DTO); ok {
		return v.Validate()
	}
	return nil
}

// ValidateMap validates a map payload against validation rules.
func ValidateMap(data map[string]any, rules map[string]string) error {
	return validation.Map(data, rules)
}

// DecodeAndValidate decodes a JSON request body into dst and validates it with ValidateDTO.
func DecodeAndValidate(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return err
	}
	return ValidateDTO(dst)
}

// BindDTO decodes a JSON request body into a newly allocated DTO of type T and validates it.
func BindDTO[T any](r *http.Request) (T, error) {
	var dto T
	if err := DecodeAndValidate(r, &dto); err != nil {
		return dto, err
	}
	return dto, nil
}
