# Unified Licensing (`license`)

Import: `pkg.krewire.com/go/security/license`

## Purpose

The `license` package provides Ed25519 asymmetric licensing, offline posture evaluation (zero single point of failure), graceful `free`-tier fallback for unlicensed or expired applications, zero-downtime root key rotation (`OfficialPublicKeys`), and N-of-N XOR cryptographic share splitting (`SplitSigningKey` / `CombineSigningKeyShares`).

---

## Main API

- **`GenerateKeyPair() (appKey, signingKey string, err error)`**: Generates an Ed25519 public `APP_KEY` (`base64:...`) and offline issuer `KREWIRE_SIGNING_KEY` (`krw_priv_...`).
- **`Sign(subject, tier, signingKey string) (string, error)`** / **`SignWithOptions(opts SignOptions, signingKey string) (string, error)`**: Issues a signed `KREWIRE_LICENSE_KEY` (`krw_lic_...`) embedding `subject`, `tier` (`TierFree`, `TierPro`, `TierTeam`, `TierEnterprise`, `TierPlatform`), and optional `ID`, `ExpiresAt`, and `Features`.
- **`Verify(subject, appKey, licenseKey string) (*Claims, bool)`**: Verifies a license against a public key.
- **`VerifyOfficial(subject, licenseKey string) (*Claims, bool)`**: Verifies a license strictly against Krewire's trusted `OfficialPublicKeys`.
- **`Evaluate(subject, appKey, licenseKey string) Posture`** / **`EvaluateFromEnv() Posture`**: Evaluates active license posture offline (reading `APP_KEY`, `KREWIRE_LICENSE_KEY`, and optional `KREWIRE_LICENSE_SUBJECT`) without blocking unlicensed or expired apps (`TierFree` fallback).
- **`RequireTier(p Posture, minTier string) func(http.Handler) http.Handler`**: Middleware gating advanced/enterprise routes behind `minTier`.
- **`RequireFeature(p Posture, feature string) func(http.Handler) http.Handler`**: Middleware gating routes behind a specific licensed feature entitlement.
- **`SplitSigningKey(signingKey string, n int)`** / **`CombineSigningKeyShares(shares []string)`**: Splits and reconstructs the issuer root private key across `n` independent XOR shares (all `n` shares required).
