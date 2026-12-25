// Package security provides a unified entry point for Krewire security:
// encryption/signing, validation, licensing, CSRF, and HTTP hardening headers.
// Subpackages remain available for backward compatibility.
package security

import (
	crypto "pkg.krewire.com/go/security/crypto"
	sec "pkg.krewire.com/go/security/http"
	"pkg.krewire.com/go/security/license"
	"pkg.krewire.com/go/security/validation"
)

// Crypto & signing.
type (
	Encrypter = crypto.Encrypter
	Signer    = crypto.Signer
)

var (
	GenerateKey    = crypto.GenerateKey
	ParseKey       = crypto.ParseKey
	NewEncrypter   = crypto.NewEncrypter
	NewSigner      = crypto.NewSigner
	HashPassword   = crypto.HashPassword
	VerifyPassword = crypto.VerifyPassword
	RandomToken    = crypto.RandomToken
)

func EncryptJSON[T any](e *Encrypter, v T) (string, error) {
	return crypto.EncryptJSON(e, v)
}

func DecryptJSON[T any](e *Encrypter, token string) (T, error) {
	return crypto.DecryptJSON[T](e, token)
}

// Validation.
type (
	FieldError      = validation.FieldError
	ValidationError = validation.ValidationError
)

var (
	ValidateStruct = validation.Struct
	ValidateMap    = validation.Map
	ValidateField  = validation.Field
)

// Licensing.
type (
	LicenseClaims  = license.Claims
	LicensePosture = license.Posture
)

var (
	EvaluateLicenseFromEnv = license.EvaluateFromEnv
	RequireTier            = license.RequireTier
	RequireFeature         = license.RequireFeature
)

// HTTP security & CSRF.
type (
	CSRFOptions     = sec.CSRFOptions
	SecurityOptions = sec.SecurityOptions
)

var (
	CSRF            = sec.CSRF
	CSRFFrom        = sec.CSRFFrom
	SecurityHeaders = sec.SecurityHeaders
)
