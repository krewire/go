# Package Reference: `validation`

Import: `pkg.krewire.com/go/security/validation`

## 1. Purpose & Architecture

The `validation` package provides a framework-agnostic, reflection-based struct and scalar validation engine in 100% standard-library Go. It allows HTTP handlers, CLI commands, and domain models to share one unified validation rule syntax without external dependencies.

For deep validation rules and custom rule registration, see [Configuration & Validation Guide](./system/config-and-validation.md).

---

## 2. Main API Reference

- **`validation.Struct(v any) error`**: Validates a struct or struct pointer against its `validate` tags. Returns `nil` on success or `*validation.ValidationError` detailing failing fields.
- **`validation.Field(value any, tag string) error`**: Validates an individual scalar value against a rule string.
- **`validation.RegisterRule(name string, fn rules.Evaluator)`**: Registers or overrides a custom validation rule safely for concurrent use.
- **`(*validation.ValidationError).Map() map[string]string`**: Returns a field-to-message lookup map suitable for JSON API responses.
- **Built-in Rules**:
  - `required`: Non-zero value.
  - `omitempty`: Skips remaining rules when the value is zero.
  - `min=N` / `max=N`: Minimum/maximum numeric value or Unicode rune count / slice / map / array length.
  - `len=N`: Exact Unicode rune count or slice / map / array length.
  - `gt=N` / `gte=N` / `lt=N` / `lte=N`: Strict or inclusive numeric bounds.
  - `email`: Valid RFC 5322 email address format.
  - `url`: Valid `http` or `https` URL with a non-empty host.
  - `uuid`: Canonical 8-4-4-4-12 hexadecimal UUID.
  - `slug`: Lowercase alphanumeric words joined by single hyphens.
  - `alpha` / `alphanum`: ASCII letters or letters and digits only.
  - `numeric`: Valid numeric string or numeric Go kind.
  - `ip`: Valid IPv4 or IPv6 address.
  - `oneof=a b c`: Value must be one of the listed choices.
  - `pattern=regex`: Value must match the anchored regular expression.

---

## 3. Usage Example

```go
package main

import (
    "fmt"
    "pkg.krewire.com/go/security/validation"
)

type SignupPayload struct {
    Username string `validate:"required,min=3,max=30"`
    Email    string `validate:"required,email"`
    Role     string `validate:"required,oneof=user admin"`
}

func main() {
    payload := SignupPayload{
        Username: "al",
        Email:    "invalid-email",
        Role:     "superuser",
    }

    err := validation.Struct(payload)
    if err != nil {
        fmt.Println("Validation failed:", err)
    }
}
```

---

## 4. Alignment with the Three Pillars (3S)

- **Secure (S1)**: Validates invariants before untrusted user input reaches SQL builders, shell executors, or filesystem storage.
- **Sustainable (S2)**: Go-First standard library; no bloated external dependencies.
- **Scalable (S3)**: Reusable across web APIs, TUI command arguments, and background job payloads.
