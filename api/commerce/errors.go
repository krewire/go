package commerce

import (
	"errors"
	"strings"
)

// ErrValidation classifies input that failed validation. Match it with
// errors.Is; the concrete *ValidationError lists the failing fields. Map it to
// HTTP 422 Unprocessable Content.
var ErrValidation = errors.New("commerce: validation failed")

// ErrProviderNotConfigured reports a provider that lacks the credential an
// operation needs. VerifyWebhook returns it instead of accepting a payload it
// cannot check.
var ErrProviderNotConfigured = errors.New("commerce: payment provider not configured")

// FieldError describes one invalid field. Field is a dotted path such as
// "variants[1].price" or "buyer.phone"; Code is a stable machine-readable code.
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ValidationError carries every field that failed validation.
type ValidationError struct {
	Fields []FieldError `json:"fields"`
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + ": " + f.Message
	}
	return "commerce: validation failed: " + strings.Join(parts, "; ")
}

// Is makes errors.Is(err, ErrValidation) true.
func (e *ValidationError) Is(target error) bool { return target == ErrValidation }

// fieldErrs accumulates field errors and becomes a *ValidationError.
type fieldErrs []FieldError

func (f *fieldErrs) add(field, code, msg string) {
	*f = append(*f, FieldError{Field: field, Code: code, Message: msg})
}

// nest appends err's field errors under prefix, or a single error when err is
// not a *ValidationError.
func (f *fieldErrs) nest(prefix string, err error) {
	if err == nil {
		return
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		f.add(prefix, "invalid", err.Error())
		return
	}
	for _, fe := range ve.Fields {
		fe.Field = prefix + "." + fe.Field
		*f = append(*f, fe)
	}
}

func (f fieldErrs) err() error {
	if len(f) == 0 {
		return nil
	}
	return &ValidationError{Fields: f}
}
