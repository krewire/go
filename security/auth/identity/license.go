package identity

import "pkg.krewire.com/go/security/license"

const (
	OfficialPublicKey = license.OfficialPublicKey
	TierFree          = license.TierFree
	TierPro           = license.TierPro
	TierTeam          = license.TierTeam
	TierEnterprise    = license.TierEnterprise
	TierPlatform      = license.TierPlatform
)

type (
	LicenseClaims      = license.Claims
	LicensePosture     = license.Posture
	LicenseSignOptions = license.SignOptions
)

var (
	OfficialPublicKeys      = license.OfficialPublicKeys
	GenerateLicenseKeyPair  = license.GenerateKeyPair
	SignLicense             = license.Sign
	SignLicenseWithOptions  = license.SignWithOptions
	VerifyLicense           = license.Verify
	VerifyOfficialLicense   = license.VerifyOfficial
	EvaluateLicensePosture  = license.Evaluate
	SplitSigningKey         = license.SplitSigningKey
	CombineSigningKeyShares = license.CombineSigningKeyShares
)
