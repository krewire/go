// Package license provides Ed25519 asymmetric licensing, offline posture
// evaluation (zero SPOF), graceful free-tier fallback, root key rotation, and
// N-of-N XOR share splitting for the Krewire ecosystem.
package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	licensePrefix    = "krw_lic_"
	privateKeyPrefix = "krw_priv_"
	appKeyPrefix     = "base64:"
	sharePrefix      = "krw_share_"

	// OfficialPublicKey is Krewire's primary global Ed25519 root public key.
	OfficialPublicKey = "base64:sbAfyFzxbLvmNazBIc/tUtJSJGbaKocI3V17R5V9IHE="
)

// OfficialPublicKeys lists all trusted Ed25519 root public keys (primary +
// optional standby rotation key for zero-downtime root key rotation).
var OfficialPublicKeys = []string{
	OfficialPublicKey,
}

// Canonical license tiers in ascending privilege order.
const (
	TierFree       = "free"
	TierPro        = "pro"
	TierTeam       = "team"
	TierEnterprise = "enterprise"
	TierPlatform   = "platform"
)

var tierRank = map[string]int{
	TierFree:       0,
	TierPro:        1,
	TierTeam:       2,
	TierEnterprise: 3,
	TierPlatform:   4,
}

// Claims represents the verified payload inside a signed KREWIRE_LICENSE_KEY.
type Claims struct {
	ID        string   `json:"jti,omitempty"`
	Subject   string   `json:"sub"`
	Tier      string   `json:"tier"`
	IssuedAt  int64    `json:"iat"`
	ExpiresAt int64    `json:"exp,omitempty"`
	Features  []string `json:"features,omitempty"`
}

// SignOptions configures optional claims when issuing a signed license key.
type SignOptions struct {
	ID        string
	Subject   string
	Tier      string
	ExpiresAt int64
	Features  []string
}

// Posture summarizes the runtime license and security posture of an application.
// Unlicensed or expired applications continue running on TierFree without advanced security guarantees.
type Posture struct {
	Licensed         bool     `json:"licensed"`
	Official         bool     `json:"official"`
	Expired          bool     `json:"expired,omitempty"`
	Tier             string   `json:"tier"`
	Subject          string   `json:"subject,omitempty"`
	ID               string   `json:"id,omitempty"`
	Features         []string `json:"features,omitempty"`
	AdvancedSecurity bool     `json:"advanced_security"`
	IssuedAt         int64    `json:"issued_at,omitempty"`
	ExpiresAt        int64    `json:"expires_at,omitempty"`
}

// GenerateKeyPair generates an Ed25519 asymmetric keypair:
//   - appKey ("base64:..."): public verification key stored as APP_KEY.
//   - signingKey ("krw_priv_..."): private signing key kept offline by the issuer.
func GenerateKeyPair() (appKey, signingKey string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate ed25519 keypair: %w", err)
	}
	return appKeyPrefix + base64.StdEncoding.EncodeToString(pub),
		privateKeyPrefix + base64.RawURLEncoding.EncodeToString(priv),
		nil
}

// Sign creates a self-contained Ed25519-signed KREWIRE_LICENSE_KEY for subject and tier.
func Sign(subject, tier, signingKey string) (string, error) {
	return SignWithOptions(SignOptions{
		Subject: subject,
		Tier:    tier,
	}, signingKey)
}

// SignWithOptions creates a self-contained Ed25519-signed KREWIRE_LICENSE_KEY
// with optional expiration, token ID, and feature entitlements.
func SignWithOptions(opts SignOptions, signingKey string) (string, error) {
	priv, err := parseSigningKey(signingKey)
	if err != nil {
		return "", err
	}
	sub := strings.ToLower(strings.TrimSpace(opts.Subject))
	if sub == "" {
		return "", fmt.Errorf("license subject is required")
	}
	t := strings.ToLower(strings.TrimSpace(opts.Tier))
	if t == "" {
		t = TierPlatform
	}
	if _, ok := tierRank[t]; !ok {
		return "", fmt.Errorf("invalid license tier %q", opts.Tier)
	}
	var features []string
	for _, f := range opts.Features {
		if trimmed := strings.ToLower(strings.TrimSpace(f)); trimmed != "" {
			features = append(features, trimmed)
		}
	}
	claims := Claims{
		ID:        strings.TrimSpace(opts.ID),
		Subject:   sub,
		Tier:      t,
		IssuedAt:  time.Now().UTC().Unix(),
		ExpiresAt: opts.ExpiresAt,
		Features:  features,
	}
	rawPayload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(rawPayload)
	sig := ed25519.Sign(priv, []byte(encodedPayload))
	return licensePrefix + encodedPayload + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// Verify verifies licenseKey against public appKey and optional subject.
func Verify(subject, appKey, licenseKey string) (*Claims, bool) {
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
	var claims Claims
	if err := json.Unmarshal(rawPayload, &claims); err != nil {
		return nil, false
	}
	if sub := strings.ToLower(strings.TrimSpace(subject)); sub != "" && !strings.EqualFold(claims.Subject, sub) {
		return nil, false
	}
	return &claims, true
}

// VerifyOfficial verifies licenseKey strictly against Krewire's trusted OfficialPublicKeys.
func VerifyOfficial(subject, licenseKey string) (*Claims, bool) {
	for _, pub := range OfficialPublicKeys {
		if claims, ok := Verify(subject, pub, licenseKey); ok {
			return claims, true
		}
	}
	return nil, false
}

// Evaluate computes runtime license posture offline (zero SPOF).
// Unlicensed or expired applications continue running on TierFree without advanced security.
func Evaluate(subject, appKey, licenseKey string) Posture {
	tok := strings.TrimSpace(licenseKey)
	if tok == "" {
		return Posture{Tier: TierFree}
	}
	now := time.Now().UTC().Unix()
	if claims, ok := VerifyOfficial(subject, tok); ok {
		return postureFromClaims(claims, true, now)
	}
	if strings.TrimSpace(appKey) != "" {
		if claims, ok := Verify(subject, appKey, tok); ok {
			return postureFromClaims(claims, false, now)
		}
	}
	return Posture{Tier: TierFree}
}

func postureFromClaims(claims *Claims, official bool, now int64) Posture {
	if claims.ExpiresAt > 0 && now > claims.ExpiresAt {
		return Posture{
			Licensed:  false,
			Official:  official,
			Expired:   true,
			Tier:      TierFree,
			Subject:   claims.Subject,
			ID:        claims.ID,
			IssuedAt:  claims.IssuedAt,
			ExpiresAt: claims.ExpiresAt,
		}
	}
	tier := strings.ToLower(strings.TrimSpace(claims.Tier))
	if _, ok := tierRank[tier]; !ok {
		tier = TierFree
	}
	return Posture{
		Licensed:         true,
		Official:         official,
		Tier:             tier,
		Subject:          claims.Subject,
		ID:               claims.ID,
		Features:         claims.Features,
		AdvancedSecurity: official && tier != TierFree,
		IssuedAt:         claims.IssuedAt,
		ExpiresAt:        claims.ExpiresAt,
	}
}

// EvaluateFromEnv reads APP_KEY, KREWIRE_LICENSE_KEY, and optional
// KREWIRE_LICENSE_SUBJECT from environment variables and returns the active Posture.
func EvaluateFromEnv() Posture {
	appKey := strings.TrimSpace(os.Getenv("APP_KEY"))
	lic := strings.TrimSpace(os.Getenv("KREWIRE_LICENSE_KEY"))
	if lic == "" {
		lic = strings.TrimSpace(os.Getenv("KREWIRE_LISENCE_KEY"))
	}
	subject := strings.TrimSpace(os.Getenv("KREWIRE_LICENSE_SUBJECT"))
	return Evaluate(subject, appKey, lic)
}

// Allows reports whether posture meets or exceeds minTier.
// Unknown tiers always return false to prevent privilege bypass.
func (p Posture) Allows(minTier string) bool {
	minRank, ok := tierRank[strings.ToLower(strings.TrimSpace(minTier))]
	if !ok {
		return false
	}
	if p.Expired {
		return minRank == tierRank[TierFree]
	}
	curRank, ok := tierRank[strings.ToLower(strings.TrimSpace(p.Tier))]
	if !ok {
		curRank = tierRank[TierFree]
	}
	return curRank >= minRank
}

// HasFeature reports whether the active, non-expired license includes feature
// (or wildcard "*").
func (p Posture) HasFeature(feature string) bool {
	if !p.Licensed || p.Expired {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(feature))
	if target == "" {
		return false
	}
	for _, f := range p.Features {
		if f == "*" || strings.EqualFold(f, target) {
			return true
		}
	}
	return false
}

// RequireTier returns HTTP middleware that gates advanced/enterprise routes
// behind minTier while keeping core routes running without a license.
func RequireTier(p Posture, minTier string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !p.Allows(minTier) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusPaymentRequired)
				_, _ = w.Write([]byte(fmt.Sprintf(`{"code":"license_required","message":"tier %s or higher is required for this feature"}`, minTier)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireFeature returns HTTP middleware that gates routes behind a specific
// licensed feature entitlement.
func RequireFeature(p Posture, feature string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !p.HasFeature(feature) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusPaymentRequired)
				_, _ = w.Write([]byte(fmt.Sprintf(`{"code":"feature_required","message":"feature %q is required in active license"}`, feature)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SplitSigningKey splits an Ed25519 signing private key into n XOR shares.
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

// CombineSigningKeyShares reconstructs an Ed25519 signing private key from all shares.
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
