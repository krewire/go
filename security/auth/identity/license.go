package identity

import "pkg.krewire.com/go/security/license"

const (
	OfficialPublicKey = license.OfficialPublicKey
	TierFree          = license.TierFree
	TierPro           = license.TierPro
	TierEnterprise    = license.TierEnterprise
	TierPlatform      = license.TierPlatform
)

type (
	LicenseClaims  = license.Claims
	LicensePosture = license.Posture
)

var (
	OfficialPublicKeys      = license.OfficialPublicKeys
	GenerateLicenseKeyPair  = license.GenerateKeyPair
	SignLicense             = license.Sign
	VerifyLicense           = license.Verify
	VerifyOfficialLicense   = license.VerifyOfficial
	EvaluateLicensePosture  = license.Evaluate
	SplitSigningKey         = license.SplitSigningKey
	CombineSigningKeyShares = license.CombineSigningKeyShares
)
