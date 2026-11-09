package sso

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha256" // registers crypto.SHA256
	_ "crypto/sha512" // registers crypto.SHA384 and crypto.SHA512
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/krewire/krewire/pkg/errs"
)

// Defaults for ID token verification.
const (
	defaultIDTokenClockSkew = 2 * time.Minute
	jwksCacheTTL            = time.Hour
	jwksMinRefresh          = time.Minute
	maxJWKSBytes            = 1 << 20
	minRSAKeyBits           = 2048
)

// IDTokenClaims are the verified claims of an OpenID Connect ID token.
type IDTokenClaims struct {
	Issuer          string
	Subject         string
	Audience        []string
	AuthorizedParty string
	ExpiresAt       time.Time
	IssuedAt        time.Time
	Nonce           string
	Email           string
	EmailVerified   bool
	Name            string
	Picture         string
	// Raw holds every claim of the token payload.
	Raw map[string]any
}

// SSOUser converts verified ID token claims into the provider-neutral user
// shape returned by UserInfo.
func (c *IDTokenClaims) SSOUser(provider string) *SSOUser {
	return &SSOUser{
		ID:        c.Subject,
		Email:     c.Email,
		Name:      c.Name,
		Picture:   c.Picture,
		Provider:  provider,
		RawClaims: c.Raw,
	}
}

// WithNonce adds the OIDC nonce parameter to the authorization request. The
// caller stores the nonce with the login state and passes it to
// VerifyIDToken.
func WithNonce(nonce string) AuthCodeOption {
	return func(params map[string]string) {
		params["nonce"] = nonce
	}
}

// GenerateNonce returns a random URL-safe nonce for WithNonce.
func GenerateNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// VerifyIDToken validates an ID token returned by Exchange: the JWS signature
// against the provider's JWKS (RS256/384/512, PS256/384/512, ES256/384/512;
// "none" and HMAC algorithms are rejected), iss against OIDCConfig.Issuer,
// aud (and azp) against the client ID, exp/iat/nbf with OIDCConfig.ClockSkew
// tolerance, and the nonce against expectedNonce, which is required.
//
// Keys come from OIDCConfig.JWKSURL or, when that is empty, from the
// jwks_uri of the issuer's discovery document. They are cached for an hour
// and refetched (at most once a minute) when a token names an unknown kid.
func (p *OIDCProvider) VerifyIDToken(ctx context.Context, rawIDToken, expectedNonce string) (*IDTokenClaims, error) {
	if p.cfg.Issuer == "" {
		return nil, errs.UsageError("sso: OIDCConfig.Issuer is required to verify ID tokens")
	}
	if expectedNonce == "" {
		return nil, errs.UsageError("sso: an expected nonce is required to verify ID tokens")
	}

	parts := strings.Split(rawIDToken, ".")
	if len(parts) != 3 {
		return nil, errs.FailureError("sso: malformed ID token")
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := decodeSegment(parts[0], &header); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: decode ID token header: %v", err))
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errs.FailureError("sso: decode ID token signature")
	}
	alg, ok := jwsAlgorithms[header.Alg]
	if !ok {
		return nil, errs.FailureError(fmt.Sprintf("sso: unsupported ID token algorithm %q", header.Alg))
	}

	keys, err := p.keysFor(ctx, header.Kid)
	if err != nil {
		return nil, err
	}
	signingInput := []byte(parts[0] + "." + parts[1])
	verified := false
	for _, key := range keys {
		if alg.verify(key, signingInput, sig) == nil {
			verified = true
			break
		}
	}
	if !verified {
		return nil, errs.FailureError("sso: ID token signature verification failed")
	}

	var raw map[string]any
	if err := decodeSegment(parts[1], &raw); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: decode ID token claims: %v", err))
	}
	claims, err := p.checkClaims(raw, expectedNonce)
	if err != nil {
		return nil, err
	}
	return claims, nil
}

func (p *OIDCProvider) checkClaims(raw map[string]any, expectedNonce string) (*IDTokenClaims, error) {
	skew := p.cfg.ClockSkew
	if skew <= 0 {
		skew = defaultIDTokenClockSkew
	}
	now := time.Now()

	c := &IDTokenClaims{Raw: raw}
	c.Issuer, _ = raw["iss"].(string)
	c.Subject, _ = raw["sub"].(string)
	c.AuthorizedParty, _ = raw["azp"].(string)
	c.Nonce, _ = raw["nonce"].(string)
	c.Email, _ = raw["email"].(string)
	c.EmailVerified, _ = raw["email_verified"].(bool)
	c.Name, _ = raw["name"].(string)
	c.Picture, _ = raw["picture"].(string)
	switch aud := raw["aud"].(type) {
	case string:
		c.Audience = []string{aud}
	case []any:
		for _, a := range aud {
			if s, ok := a.(string); ok {
				c.Audience = append(c.Audience, s)
			}
		}
	}

	if c.Issuer != p.cfg.Issuer {
		return nil, errs.FailureError(fmt.Sprintf("sso: ID token issuer %q does not match %q", c.Issuer, p.cfg.Issuer))
	}
	if c.Subject == "" {
		return nil, errs.FailureError("sso: ID token has no subject")
	}
	audOK := false
	for _, a := range c.Audience {
		if a == p.cfg.ClientID {
			audOK = true
		}
	}
	if !audOK {
		return nil, errs.FailureError("sso: ID token audience does not include this client")
	}
	if c.AuthorizedParty != "" && c.AuthorizedParty != p.cfg.ClientID {
		return nil, errs.FailureError("sso: ID token azp does not match this client")
	}
	if len(c.Audience) > 1 && c.AuthorizedParty == "" {
		return nil, errs.FailureError("sso: ID token with multiple audiences has no azp")
	}

	exp, ok := numericDate(raw["exp"])
	if !ok {
		return nil, errs.FailureError("sso: ID token has no exp")
	}
	c.ExpiresAt = exp
	if !now.Add(-skew).Before(exp) {
		return nil, errs.FailureError("sso: ID token expired")
	}
	iat, ok := numericDate(raw["iat"])
	if !ok {
		return nil, errs.FailureError("sso: ID token has no iat")
	}
	c.IssuedAt = iat
	if iat.After(now.Add(skew)) {
		return nil, errs.FailureError("sso: ID token issued in the future")
	}
	if nbf, ok := numericDate(raw["nbf"]); ok && nbf.After(now.Add(skew)) {
		return nil, errs.FailureError("sso: ID token not yet valid")
	}
	if subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(expectedNonce)) != 1 {
		return nil, errs.FailureError("sso: ID token nonce mismatch")
	}
	return c, nil
}

func numericDate(v any) (time.Time, bool) {
	f, ok := v.(float64)
	if !ok || f <= 0 {
		return time.Time{}, false
	}
	return time.Unix(int64(f), 0), true
}

func decodeSegment(seg string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// ----------------------------------------------------------------------------
// JWS algorithms
// ----------------------------------------------------------------------------

type jwsAlgorithm struct {
	hash   crypto.Hash
	family string // "RS", "PS" or "ES"
	curve  elliptic.Curve
}

var jwsAlgorithms = map[string]jwsAlgorithm{
	"RS256": {hash: crypto.SHA256, family: "RS"},
	"RS384": {hash: crypto.SHA384, family: "RS"},
	"RS512": {hash: crypto.SHA512, family: "RS"},
	"PS256": {hash: crypto.SHA256, family: "PS"},
	"PS384": {hash: crypto.SHA384, family: "PS"},
	"PS512": {hash: crypto.SHA512, family: "PS"},
	"ES256": {hash: crypto.SHA256, family: "ES", curve: elliptic.P256()},
	"ES384": {hash: crypto.SHA384, family: "ES", curve: elliptic.P384()},
	"ES512": {hash: crypto.SHA512, family: "ES", curve: elliptic.P521()},
}

func (a jwsAlgorithm) verify(key crypto.PublicKey, input, sig []byte) error {
	h := a.hash.New()
	h.Write(input)
	digest := h.Sum(nil)
	switch a.family {
	case "RS", "PS":
		pub, ok := key.(*rsa.PublicKey)
		if !ok {
			return fmt.Errorf("key type mismatch")
		}
		if a.family == "RS" {
			return rsa.VerifyPKCS1v15(pub, a.hash, digest, sig)
		}
		return rsa.VerifyPSS(pub, a.hash, digest, sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	case "ES":
		pub, ok := key.(*ecdsa.PublicKey)
		if !ok || pub.Curve != a.curve {
			return fmt.Errorf("key type mismatch")
		}
		size := (a.curve.Params().BitSize + 7) / 8
		if len(sig) != 2*size {
			return fmt.Errorf("bad signature length")
		}
		r := new(big.Int).SetBytes(sig[:size])
		s := new(big.Int).SetBytes(sig[size:])
		if !ecdsa.Verify(pub, digest, r, s) {
			return fmt.Errorf("invalid signature")
		}
		return nil
	}
	return fmt.Errorf("unsupported algorithm")
}

// ----------------------------------------------------------------------------
// JWKS retrieval and caching
// ----------------------------------------------------------------------------

type jsonWebKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// keysFor returns the candidate verification keys for kid, refreshing the
// cached key set when it is stale or does not contain kid.
func (p *OIDCProvider) keysFor(ctx context.Context, kid string) ([]crypto.PublicKey, error) {
	p.jwksMu.Lock()
	defer p.jwksMu.Unlock()

	now := time.Now()
	stale := p.jwks == nil || now.Sub(p.jwksFetched) > jwksCacheTTL
	_, known := p.jwks[kid]
	if stale || (kid != "" && !known && now.Sub(p.jwksFetched) > jwksMinRefresh) {
		keys, err := p.fetchJWKS(ctx)
		if err != nil {
			if p.jwks == nil {
				return nil, err
			}
		} else {
			p.jwks = keys
			p.jwksFetched = now
		}
	}

	if kid != "" {
		if key, ok := p.jwks[kid]; ok {
			return []crypto.PublicKey{key}, nil
		}
		return nil, errs.FailureError(fmt.Sprintf("sso: no JWKS key with kid %q", kid))
	}
	all := make([]crypto.PublicKey, 0, len(p.jwks))
	for _, key := range p.jwks {
		all = append(all, key)
	}
	if len(all) == 0 {
		return nil, errs.FailureError("sso: JWKS contains no usable signing keys")
	}
	return all, nil
}

func (p *OIDCProvider) fetchJWKS(ctx context.Context) (map[string]crypto.PublicKey, error) {
	jwksURL := p.cfg.JWKSURL
	if jwksURL == "" {
		var discovery struct {
			Issuer  string `json:"issuer"`
			JWKSURI string `json:"jwks_uri"`
		}
		if err := p.getJSON(ctx, strings.TrimSuffix(p.cfg.Issuer, "/")+"/.well-known/openid-configuration", &discovery); err != nil {
			return nil, err
		}
		if discovery.Issuer != p.cfg.Issuer || discovery.JWKSURI == "" {
			return nil, errs.FailureError("sso: discovery document issuer or jwks_uri mismatch")
		}
		jwksURL = discovery.JWKSURI
	}

	var set struct {
		Keys []jsonWebKey `json:"keys"`
	}
	if err := p.getJSON(ctx, jwksURL, &set); err != nil {
		return nil, err
	}
	keys := make(map[string]crypto.PublicKey)
	for i, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		pub, err := parseJWK(k)
		if err != nil {
			continue // skip keys of unsupported types or with bad parameters
		}
		kid := k.Kid
		if kid == "" {
			kid = fmt.Sprintf("#%d", i)
		}
		keys[kid] = pub
	}
	if len(keys) == 0 {
		return nil, errs.FailureError("sso: JWKS contains no usable signing keys")
	}
	return keys, nil
}

func (p *OIDCProvider) getJSON(ctx context.Context, target string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("sso: fetch %s: %v", target, err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errs.FailureError(fmt.Sprintf("sso: fetch %s: HTTP %d", target, res.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxJWKSBytes))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return errs.FailureError(fmt.Sprintf("sso: decode %s: %v", target, err))
	}
	return nil
}

func parseJWK(k jsonWebKey) (crypto.PublicKey, error) {
	switch k.Kty {
	case "RSA":
		n, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return nil, err
		}
		e, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil || len(e) == 0 || len(e) > 4 {
			return nil, fmt.Errorf("bad RSA exponent")
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if pub.N.BitLen() < minRSAKeyBits || pub.E < 3 {
			return nil, fmt.Errorf("weak RSA key")
		}
		return pub, nil
	case "EC":
		var curve elliptic.Curve
		switch k.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, fmt.Errorf("unsupported curve")
		}
		x, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return nil, err
		}
		y, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return nil, err
		}
		size := (curve.Params().BitSize + 7) / 8
		if len(x) != size || len(y) != size {
			return nil, fmt.Errorf("bad EC coordinates")
		}
		point := append(append([]byte{4}, x...), y...)
		return ecdsa.ParseUncompressedPublicKey(curve, point)
	}
	return nil, fmt.Errorf("unsupported key type")
}
