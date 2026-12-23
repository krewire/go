package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	licensePrefix    = "krw_lic_"
	privateKeyPrefix = "krw_priv_"
	appKeyPrefix     = "base64:"

	// OfficialPublicKey is the single global Ed25519 root public key for Krewire
	// official licenses. Only Krewire's issuer holds the matching KREWIRE_SIGNING_KEY.
	OfficialPublicKey = "base64:sbAfyFzxbLvmNazBIc/tUtJSJGbaKocI3V17R5V9IHE="
)

// LicensePosture summarizes the runtime license and security posture of an application.
// Unlicensed applications continue running on TierFree without advanced security guarantees.
type LicensePosture struct {
	Licensed         bool   `json:"licensed"`
	Official         bool   `json:"official"`
	Tier             string `json:"tier"`
	Subject          string `json:"subject,omitempty"`
	AdvancedSecurity bool   `json:"advanced_security"`
	IssuedAt         int64  `json:"issued_at,omitempty"`
}

// Canonical license tiers supported by KREWIRE_LICENSE_KEY.
const (
	TierFree       = "free"
	TierPro        = "pro"
	TierEnterprise = "enterprise"
	TierPlatform   = "platform"
)

// LicenseClaims represents the verified payload inside a signed KREWIRE_LICENSE_KEY.
type LicenseClaims struct {
	Subject  string `json:"sub"`
	Tier     string `json:"tier"`
	IssuedAt int64  `json:"iat"`
}

// GenerateLicenseKeyPair generates an Ed25519 asymmetric keypair:
//   - appKey ("base64:..."): the public verification key stored as APP_KEY on the server.
//   - signingKey ("krw_priv_..."): the private signing key kept offline by the issuer.
func GenerateLicenseKeyPair() (appKey, signingKey string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate ed25519 keypair: %w", err)
	}
	appKey = appKeyPrefix + base64.StdEncoding.EncodeToString(pub)
	signingKey = privateKeyPrefix + base64.RawURLEncoding.EncodeToString(priv)
	return appKey, signingKey, nil
}

// SignLicense creates a self-contained Ed25519-signed KREWIRE_LICENSE_KEY for
// subject and tier using the offline signingKey. No separate hash is required.
func SignLicense(subject, tier, signingKey string) (string, error) {
	priv, err := parseSigningKey(signingKey)
	if err != nil {
		return "", err
	}
	sub := strings.ToLower(strings.TrimSpace(subject))
	if sub == "" {
		return "", fmt.Errorf("license subject is required")
	}
	t := strings.ToLower(strings.TrimSpace(tier))
	if t == "" {
		t = TierPlatform
	}
	claims := LicenseClaims{
		Subject:  sub,
		Tier:     t,
		IssuedAt: time.Now().UTC().Unix(),
	}
	rawPayload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(rawPayload)
	sig := ed25519.Sign(priv, []byte(encodedPayload))
	return licensePrefix + encodedPayload + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// VerifyLicense verifies licenseKey directly against the server's public APP_KEY
// (just like SSH public key verification) and ensures the signed subject matches.
func VerifyLicense(subject, appKey, licenseKey string) (*LicenseClaims, bool) {
	pub, err := parseAppPublicKey(appKey)
	if err != nil {
		return nil, false
	}
	tok := strings.TrimSpace(licenseKey)
	if !strings.HasPrefix(tok, licensePrefix) {
		return nil, false
	}
	body := strings.TrimPrefix(tok, licensePrefix)
	dot := strings.IndexByte(body, '.')
	if dot <= 0 || dot >= len(body)-1 {
		return nil, false
	}
	encodedPayload := body[:dot]
	encodedSig := body[dot+1:]

	sig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, false
	}
	if !ed25519.Verify(pub, []byte(encodedPayload), sig) {
		return nil, false
	}
	rawPayload, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return nil, false
	}
	var claims LicenseClaims
	if err := json.Unmarshal(rawPayload, &claims); err != nil {
		return nil, false
	}
	if sub := strings.ToLower(strings.TrimSpace(subject)); sub != "" && !strings.EqualFold(claims.Subject, sub) {
		return nil, false
	}
	return &claims, true
}

// OfficialPublicKeys lists all trusted Ed25519 root public keys (primary +
// optional standby rotation key for zero-downtime root key rotation).
var OfficialPublicKeys = []string{
	OfficialPublicKey,
}

// VerifyOfficialLicense verifies licenseKey strictly against Krewire's trusted
// OfficialPublicKeys. Self-generated APP_KEY pairs cannot forge this.
func VerifyOfficialLicense(subject, licenseKey string) (*LicenseClaims, bool) {
	for _, pub := range OfficialPublicKeys {
		if claims, ok := VerifyLicense(subject, pub, licenseKey); ok {
			return claims, true
		}
	}
	return nil, false
}

// EvaluateLicensePosture evaluates KREWIRE_LICENSE_KEY offline (zero SPOF).
// Applications without a license gracefully run on TierFree without advanced
// security guarantees; official Krewire licenses enable AdvancedSecurity.
func EvaluateLicensePosture(subject, appKey, licenseKey string) LicensePosture {
	tok := strings.TrimSpace(licenseKey)
	if tok == "" {
		return LicensePosture{Tier: TierFree}
	}
	if claims, ok := VerifyOfficialLicense(subject, tok); ok {
		return LicensePosture{
			Licensed:         true,
			Official:         true,
			Tier:             claims.Tier,
			Subject:          claims.Subject,
			AdvancedSecurity: claims.Tier != TierFree,
			IssuedAt:         claims.IssuedAt,
		}
	}
	if strings.TrimSpace(appKey) != "" {
		if claims, ok := VerifyLicense(subject, appKey, tok); ok {
			return LicensePosture{
				Licensed:         true,
				Official:         false,
				Tier:             claims.Tier,
				Subject:          claims.Subject,
				AdvancedSecurity: false,
				IssuedAt:         claims.IssuedAt,
			}
		}
	}
	return LicensePosture{Tier: TierFree}
}

func parseAppPublicKey(appKey string) (ed25519.PublicKey, error) {
	s := strings.TrimSpace(appKey)
	s = strings.TrimPrefix(s, appKeyPrefix)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawURLEncoding.DecodeString(s)
	}
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid Ed25519 APP_KEY public key")
	}
	return ed25519.PublicKey(b), nil
}

func parseSigningKey(signingKey string) (ed25519.PrivateKey, error) {
	s := strings.TrimSpace(signingKey)
	s = strings.TrimPrefix(s, privateKeyPrefix)
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.StdEncoding.DecodeString(s)
	}
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid Ed25519 signing private key")
	}
	return ed25519.PrivateKey(b), nil
}

const sharePrefix = "krw_share_"

// SplitSigningKey splits an Ed25519 signing private key into n cryptographic
// XOR shares so no single backup location reveals the root key. All n shares
// are required to reconstruct the key via CombineSigningKeyShares.
func SplitSigningKey(signingKey string, n int) ([]string, error) {
	if n < 2 || n > 10 {
		return nil, fmt.Errorf("split shares must be between 2 and 10")
	}
	priv, err := parseSigningKey(signingKey)
	if err != nil {
		return nil, err
	}
	acc := make([]byte, len(priv))
	copy(acc, priv)

	out := make([]string, n)
	for i := 0; i < n-1; i++ {
		pad := make([]byte, len(priv))
		if _, err := rand.Read(pad); err != nil {
			return nil, fmt.Errorf("generate share entropy: %w", err)
		}
		for j := range acc {
			acc[j] ^= pad[j]
		}
		out[i] = sharePrefix + base64.RawURLEncoding.EncodeToString(pad)
	}
	out[n-1] = sharePrefix + base64.RawURLEncoding.EncodeToString(acc)
	return out, nil
}

// CombineSigningKeyShares reconstructs an Ed25519 signing private key from all
// shares produced by SplitSigningKey.
func CombineSigningKeyShares(shares []string) (string, error) {
	if len(shares) < 2 {
		return "", fmt.Errorf("at least 2 shares are required to reconstruct signing key")
	}
	combined := make([]byte, ed25519.PrivateKeySize)
	for _, s := range shares {
		trimmed := strings.TrimSpace(s)
		if !strings.HasPrefix(trimmed, sharePrefix) {
			return "", fmt.Errorf("invalid signing key share format")
		}
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, sharePrefix))
		if err != nil || len(b) != ed25519.PrivateKeySize {
			return "", fmt.Errorf("invalid signing key share length")
		}
		for j := range combined {
			combined[j] ^= b[j]
		}
	}
	return privateKeyPrefix + base64.RawURLEncoding.EncodeToString(combined), nil
}
