// Package security provides a unified entry point for Krewire security:
// encryption/signing, validation, licensing, CSRF, and HTTP hardening headers.
// Subpackages remain available for backward compatibility.
package security

import (
	"context"

	"pkg.krewire.com/go/security/auth/authz"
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

// HTTP security, CSRF, bot detection, and honeypot protection.
type (
	CSRFOptions     = sec.CSRFOptions
	SecurityOptions = sec.SecurityOptions
	BotAction       = sec.BotAction
	BotEvent        = sec.BotEvent
	BotOptions      = sec.BotOptions
	BotOption       = sec.BotOption
	HoneypotOptions = sec.HoneypotOptions
	HoneypotOption  = sec.HoneypotOption
)

const (
	BotActionLog    = sec.BotActionLog
	BotActionBlock  = sec.BotActionBlock
	BotActionSilent = sec.BotActionSilent
)

var (
	CSRF                   = sec.CSRF
	CSRFFrom               = sec.CSRFFrom
	SecurityHeaders        = sec.SecurityHeaders
	BotDetector            = sec.BotDetector
	BotEventFrom           = sec.BotEventFrom
	WithBotAction          = sec.WithBotAction
	WithBotBlockStatus     = sec.WithBotBlockStatus
	WithBotThreshold       = sec.WithBotThreshold
	WithBotUserAgents      = sec.WithBotUserAgents
	WithBotExtraUserAgents = sec.WithBotExtraUserAgents
	WithBotAllowUserAgents = sec.WithBotAllowUserAgents
	WithBotTrapPaths       = sec.WithBotTrapPaths
	WithBotSkipPaths       = sec.WithBotSkipPaths
	WithBotFlagMissingUA   = sec.WithBotFlagMissingUA
	WithBotLogger          = sec.WithBotLogger
	WithBotKeyFunc         = sec.WithBotKeyFunc
	WithBotOnDetect        = sec.WithBotOnDetect
	WithBotCustomDetector  = sec.WithBotCustomDetector
	Honeypot               = sec.Honeypot
	HoneypotTimestamp      = sec.HoneypotTimestamp
	WithHoneypotField      = sec.WithHoneypotField
	WithHoneypotTimestamp  = sec.WithHoneypotTimestamp
	WithHoneypotSecret     = sec.WithHoneypotSecret
	WithHoneypotAction     = sec.WithHoneypotAction
	WithHoneypotStatus     = sec.WithHoneypotStatus
	WithHoneypotMethods    = sec.WithHoneypotMethods
	WithHoneypotLogger     = sec.WithHoneypotLogger
	WithHoneypotKeyFunc    = sec.WithHoneypotKeyFunc
	WithHoneypotOnDetect   = sec.WithHoneypotOnDetect
)

// Authorization policies and gate.
type (
	Policy[T any]     = authz.ResourcePolicy[T]
	PolicyFunc[T any] = authz.ResourcePolicyFunc[T]
	Gate              = authz.Gate
	PolicyGate        = authz.PolicyGate
)

var (
	ErrForbidden = authz.ErrForbidden
	NewGate      = authz.NewGate
)

// RegisterPolicy registers a typed Policy[T] onto gate.
func RegisterPolicy[T any](g *PolicyGate, p Policy[T]) {
	authz.RegisterResourcePolicy[T](g, p)
}

// Authorize evaluates action on resource for subject using gate.
func Authorize(ctx context.Context, g Gate, subject any, action string, resource any) error {
	return g.Authorize(ctx, subject, action, resource)
}
