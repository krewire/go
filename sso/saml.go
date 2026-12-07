package sso

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/errs"
)

// SAMLConfig defines Service Provider and Identity Provider metadata for SAML 2.0.
//
// ParseSAMLResponse requires EntityID (the expected Audience), ACSURL (the
// expected Destination and Recipient) and IdPEntityID (the expected Issuer).
type SAMLConfig struct {
	EntityID       string        // e.g. "https://auth.krewire.com/saml/metadata"
	ACSURL         string        // Assertion Consumer Service URL: "https://auth.krewire.com/saml/acs"
	Certificate    string        // SP X.509 Certificate (PEM or base64)
	IdPMetadata    string        // Identity Provider metadata XML or URL
	IdPCertificate string        // IdP X.509 Certificate (PEM or base64) for signature verification
	ClockSkew      time.Duration // Allowed clock skew tolerance (defaults to 2 minutes)
	// IdPEntityID is the identity provider's entity ID; the assertion (and
	// the response, when it names one) must carry it as Issuer.
	IdPEntityID string
	// AllowSHA1 accepts RSA-SHA1 signatures and SHA-1 digests. SHA-1 is
	// rejected by default.
	AllowSHA1 bool
	// AllowIdPInitiated accepts unsolicited responses (no InResponseTo) when
	// the caller passes no request ID. Unsolicited SSO is easier to replay
	// and to use for login CSRF; leave it off unless the IdP requires it.
	AllowIdPInitiated bool
	// ReplayCache records consumed assertion IDs until they expire. When
	// both it and ReplayStore are nil a process-wide cache is used, which
	// only protects a single replica.
	ReplayCache *SAMLReplayCache
	// ReplayStore, when set, takes precedence over ReplayCache. Use a store
	// shared by every replica (for example state.Redis or state.SQL from
	// github.com/krewire/services/auth/state) so an assertion is accepted at most
	// once across the deployment. Store errors reject the response.
	ReplayStore ReplayStore
	// RequireSharedReplayStore, when true, requires ReplayStore to be configured
	// with a shared storage backend, refusing process-local in-memory replay protection.
	RequireSharedReplayStore bool
	// Now returns the current time; nil means time.Now. It exists for tests
	// and for verifying recorded responses.
	Now func() time.Time
}

// ReplayStore records one-time identifiers. ClaimOnce stores key for ttl
// and reports true only for the first caller while the key is live; it must
// be atomic across every process sharing the store.
type ReplayStore interface {
	ClaimOnce(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

const (
	// DefaultMaxReplayCacheEntries is the hard memory capacity for in-memory SAML replay tracking.
	DefaultMaxReplayCacheEntries = 10000
)

var (
	// ErrReplayCacheExhausted is returned when the in-memory replay cache reaches capacity,
	// enforcing fail-closed security.
	ErrReplayCacheExhausted = errors.New("sso: saml replay cache capacity exhausted (failing closed)")
)

// SAMLReplayCache remembers consumed assertion IDs until their validity ends,
// so a captured response cannot be posted twice. It enforces a hard maximum entry
// capacity to prevent memory exhaustion and fails closed when capacity is exceeded.
type SAMLReplayCache struct {
	mu              sync.Mutex
	seen            map[string]time.Time
	maxEntries      int
	exhaustionCount int64
}

// NewSAMLReplayCache returns an empty in-memory replay cache with DefaultMaxReplayCacheEntries.
func NewSAMLReplayCache() *SAMLReplayCache {
	return NewBoundedSAMLReplayCache(DefaultMaxReplayCacheEntries)
}

// NewBoundedSAMLReplayCache returns an in-memory replay cache bounded to maxEntries.
func NewBoundedSAMLReplayCache(maxEntries int) *SAMLReplayCache {
	if maxEntries <= 0 {
		maxEntries = DefaultMaxReplayCacheEntries
	}
	return &SAMLReplayCache{
		seen:       make(map[string]time.Time),
		maxEntries: maxEntries,
	}
}

// ExhaustionCount returns the number of times the cache failed closed due to capacity exhaustion.
func (c *SAMLReplayCache) ExhaustionCount() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exhaustionCount
}

// ClaimOnce implements ReplayStore.
func (c *SAMLReplayCache) ClaimOnce(_ context.Context, key string, ttl time.Duration) (bool, error) {
	now := time.Now()
	return c.claim(key, now.Add(ttl), now)
}

// claim records id as used until expiry.
// If id was already claimed and has not expired, it returns false, nil.
// If capacity is exhausted after sweeping expired entries, it fails closed returning false, ErrReplayCacheExhausted.
func (c *SAMLReplayCache) claim(id string, expiry, now time.Time) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until, ok := c.seen[id]; ok && now.Before(until) {
		return false, nil
	}
	if len(c.seen) >= c.maxEntries/2 {
		for k, until := range c.seen {
			if !now.Before(until) {
				delete(c.seen, k)
			}
		}
	}
	if len(c.seen) >= c.maxEntries {
		c.exhaustionCount++
		return false, ErrReplayCacheExhausted
	}
	c.seen[id] = expiry
	return true, nil
}

var defaultSAMLReplayCache = NewSAMLReplayCache()

const (
	samlStatusSuccess = "urn:oasis:names:tc:SAML:2.0:status:Success"
	samlBearer        = "urn:oasis:names:tc:SAML:2.0:cm:bearer"
)

// GenerateSPMetadata produces standard SAML 2.0 XML metadata for identity provider configuration.
func GenerateSPMetadata(cfg SAMLConfig) string {
	var certXML string
	if cfg.Certificate != "" {
		cleanCert := strings.ReplaceAll(cfg.Certificate, "-----BEGIN CERTIFICATE-----", "")
		cleanCert = strings.ReplaceAll(cleanCert, "-----END CERTIFICATE-----", "")
		cleanCert = strings.TrimSpace(cleanCert)
		certXML = fmt.Sprintf(`
    <md:KeyDescriptor use="signing">
      <ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#">
        <ds:X509Data>
          <ds:X509Certificate>%s</ds:X509Certificate>
        </ds:X509Data>
      </ds:KeyInfo>
    </md:KeyDescriptor>`, cleanCert)
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="%s">
  <md:SPSSODescriptor AuthnRequestsSigned="false" WantAssertionsSigned="true" protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">%s
    <md:NameIDFormat>urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress</md:NameIDFormat>
    <md:AssertionConsumerService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="%s" index="0" isDefault="true"/>
  </md:SPSSODescriptor>
</md:EntityDescriptor>`, cfg.EntityID, certXML, cfg.ACSURL)
}

// SAMLUser represents claims parsed from a valid SAML assertion.
type SAMLUser struct {
	NameID     string
	Email      string
	FirstName  string
	LastName   string
	Attributes map[string][]string
}

// samlResponseXML is the claim view of a response. It is decoded only after
// verifySAMLDocument has established that the document has exactly one
// Assertion, a direct child of the Response, covered by a valid signature.
type samlResponseXML struct {
	XMLName      xml.Name `xml:"Response"`
	Destination  string   `xml:"Destination,attr"`
	InResponseTo string   `xml:"InResponseTo,attr"`
	Issuer       string   `xml:"Issuer"`
	Status       struct {
		StatusCode struct {
			Value string `xml:"Value,attr"`
		} `xml:"StatusCode"`
	} `xml:"Status"`
	Assertion struct {
		XMLName xml.Name `xml:"Assertion"`
		ID      string   `xml:"ID,attr"`
		Issuer  string   `xml:"Issuer"`
		Subject struct {
			NameID               string `xml:"NameID"`
			SubjectConfirmations []struct {
				Method string `xml:"Method,attr"`
				Data   struct {
					Recipient    string `xml:"Recipient,attr"`
					NotBefore    string `xml:"NotBefore,attr"`
					NotOnOrAfter string `xml:"NotOnOrAfter,attr"`
					InResponseTo string `xml:"InResponseTo,attr"`
				} `xml:"SubjectConfirmationData"`
			} `xml:"SubjectConfirmation"`
		} `xml:"Subject"`
		Conditions struct {
			NotBefore            string `xml:"NotBefore,attr"`
			NotOnOrAfter         string `xml:"NotOnOrAfter,attr"`
			AudienceRestrictions []struct {
				Audiences []string `xml:"Audience"`
			} `xml:"AudienceRestriction"`
		} `xml:"Conditions"`
		AttributeStatement struct {
			Attributes []struct {
				Name   string   `xml:"Name,attr"`
				Values []string `xml:"AttributeValue"`
			} `xml:"Attribute"`
		} `xml:"AttributeStatement"`
	} `xml:"Assertion"`
}

// SignSAMLResponse produces a digitally signed SAML 2.0 response XML string.
// It exists for tests and IdP simulators. Any existing Signature elements
// are removed; the first Assertion (or, without one, the document element)
// must carry an ID and is signed with an enveloped XML-DSig signature using
// exclusive C14N, RSA-SHA256 and a SHA-256 digest. The signature is placed
// after the signed element's Issuer, as the SAML schema requires.
func SignSAMLResponse(rawXML string, privKey *rsa.PrivateKey, certPEM string) (string, error) {
	cleanCert := strings.ReplaceAll(certPEM, "-----BEGIN CERTIFICATE-----", "")
	cleanCert = strings.ReplaceAll(cleanCert, "-----END CERTIFICATE-----", "")
	cleanCert = strings.Join(strings.Fields(cleanCert), "")

	doc := removeSignatureElement(rawXML)
	root, err := parseXMLTree([]byte(doc))
	if err != nil {
		return "", errs.UsageError(fmt.Sprintf("sso: parse saml xml for signing: %v", err))
	}
	target := root
	root.walkElements(func(n *xmlNode) {
		if target == root && n.local == "Assertion" {
			target = n
		}
	})
	id, ok := target.attr("ID")
	if !ok || id == "" {
		return "", errs.UsageError(fmt.Sprintf("sso: %s to sign has no ID attribute", target.local))
	}
	if target.end == target.startTagEnd {
		return "", errs.UsageError(fmt.Sprintf("sso: %s to sign is empty", target.local))
	}

	digest := sha256.Sum256(excC14N(target, c14nOptions{}))
	var uri strings.Builder
	_ = xml.EscapeText(&uri, []byte("#"+id))
	signedInfo := `<SignedInfo>` +
		`<CanonicalizationMethod Algorithm="` + algExcC14N + `"/>` +
		`<SignatureMethod Algorithm="` + algRSASHA256 + `"/>` +
		`<Reference URI="` + uri.String() + `"><Transforms>` +
		`<Transform Algorithm="` + algEnvelopedSignature + `"/>` +
		`<Transform Algorithm="` + algExcC14N + `"/>` +
		`</Transforms><DigestMethod Algorithm="` + algSHA256 + `"/>` +
		`<DigestValue>` + base64.StdEncoding.EncodeToString(digest[:]) + `</DigestValue>` +
		`</Reference></SignedInfo>`

	// The Signature declares its own default namespace and SignedInfo uses
	// no prefix, so its canonical form does not depend on where it is placed.
	sigTree, err := parseXMLTree([]byte(`<Signature xmlns="` + nsDSig + `">` + signedInfo + `</Signature>`))
	if err != nil {
		return "", errs.FailureError(fmt.Sprintf("sso: build SignedInfo: %v", err))
	}
	siHash := sha256.Sum256(excC14N(sigTree.elements()[0], c14nOptions{}))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, siHash[:])
	if err != nil {
		return "", errs.FailureError(fmt.Sprintf("sso: sign saml payload: %v", err))
	}
	sigXML := `<Signature xmlns="` + nsDSig + `">` + signedInfo +
		`<SignatureValue>` + base64.StdEncoding.EncodeToString(sig) + `</SignatureValue>` +
		`<KeyInfo><X509Data><X509Certificate>` + cleanCert + `</X509Certificate></X509Data></KeyInfo></Signature>`

	insertAt := target.startTagEnd
	if kids := target.elements(); len(kids) > 0 && kids[0].local == "Issuer" {
		insertAt = kids[0].end
	}
	return doc[:insertAt] + sigXML + doc[insertAt:], nil
}

// ParseSAMLResponse validates an unsolicited (IdP-initiated) response; it is
// ParseSAMLResponseForRequest with no request ID and therefore fails unless
// cfg.AllowIdPInitiated is set.
func ParseSAMLResponse(rawBase64 string, cfg SAMLConfig) (*SAMLUser, error) {
	return ParseSAMLResponseForRequest(rawBase64, cfg, "")
}

// ParseSAMLResponseForRequest decodes a Base64 SAMLResponse and returns its
// claims after enforcing:
//
//   - XML-DSig: every ds:Signature in the document (allowed only as a child
//     of the Response or of the Assertion, at most one each, at least one in
//     total) must be an enveloped signature over its parent, referenced as
//     "#<ID>", with exclusive C14N (with or without comments, honouring
//     InclusiveNamespaces PrefixList), RSA-SHA256/384/512 and a SHA-256/
//     384/512 digest (SHA-1 only with AllowSHA1), verified with the
//     configured IdP certificate. A signed Response covers its assertion.
//   - Shape: exactly one Assertion, a direct child of the Response; no
//     comments, CDATA, DTDs, processing instructions, duplicate IDs or
//     markup in attribute values (signature-wrapping hardening).
//   - Protocol: a Success status; Issuer == cfg.IdPEntityID; Destination
//     (when present) == cfg.ACSURL; an Audience equal to cfg.EntityID in
//     every AudienceRestriction; Conditions NotBefore/NotOnOrAfter; a bearer
//     SubjectConfirmation whose Recipient == cfg.ACSURL and whose
//     NotOnOrAfter has not passed; InResponseTo == requestID (or, with
//     requestID empty and AllowIdPInitiated set, no InResponseTo at all);
//     and a one-time assertion ID (ReplayStore, else ReplayCache).
func ParseSAMLResponseForRequest(rawBase64 string, cfg SAMLConfig, requestID string) (*SAMLUser, error) {
	if cfg.EntityID == "" || cfg.ACSURL == "" || cfg.IdPEntityID == "" {
		return nil, errs.UsageError("sso: SAMLConfig requires EntityID, ACSURL and IdPEntityID")
	}
	xmlBytes, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(rawBase64), ""))
	if err != nil {
		return nil, errs.UsageError("sso: invalid base64 saml response")
	}

	idpCert, err := getIDPCertificate(cfg)
	if err != nil {
		return nil, err
	}
	rsaPubKey, ok := idpCert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errs.FailureError("sso: IdP public key is not RSA")
	}

	// 1. Structure and XML signatures. Claims are read only afterwards.
	verified, err := verifySAMLDocument(xmlBytes, rsaPubKey, cfg.AllowSHA1)
	if err != nil {
		return nil, err
	}

	var resp samlResponseXML
	if err := xml.Unmarshal(xmlBytes, &resp); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: parse saml xml: %v", err))
	}
	assertion := resp.Assertion
	if assertion.ID == "" || assertion.ID != verified.assertionID {
		return nil, errs.FailureError("sso: saml assertion has no ID or is not the verified assertion")
	}

	// 2. Protocol-level checks: status, issuer, destination.
	if code := resp.Status.StatusCode.Value; code != "" && code != samlStatusSuccess {
		return nil, errs.FailureError(fmt.Sprintf("sso: saml response status %q", code))
	}
	if strings.TrimSpace(assertion.Issuer) != cfg.IdPEntityID {
		return nil, errs.FailureError(fmt.Sprintf("sso: assertion issuer %q does not match %q", strings.TrimSpace(assertion.Issuer), cfg.IdPEntityID))
	}
	if iss := strings.TrimSpace(resp.Issuer); iss != "" && iss != cfg.IdPEntityID {
		return nil, errs.FailureError(fmt.Sprintf("sso: response issuer %q does not match %q", iss, cfg.IdPEntityID))
	}
	if resp.Destination != "" && resp.Destination != cfg.ACSURL {
		return nil, errs.FailureError(fmt.Sprintf("sso: response destination %q does not match %q", resp.Destination, cfg.ACSURL))
	}
	if requestID != "" {
		if resp.InResponseTo != "" && resp.InResponseTo != requestID {
			return nil, errs.FailureError("sso: response InResponseTo does not match the request")
		}
	} else {
		if !cfg.AllowIdPInitiated {
			return nil, errs.FailureError("sso: unsolicited saml response (no request ID) rejected")
		}
		if resp.InResponseTo != "" {
			return nil, errs.FailureError("sso: response answers a request this SP did not track")
		}
	}

	// 3. Validate Assertion Timing Conditions
	clockSkew := cfg.ClockSkew
	if clockSkew <= 0 {
		clockSkew = 2 * time.Minute
	}
	now := time.Now().UTC()
	if cfg.Now != nil {
		now = cfg.Now().UTC()
	}

	conditions := assertion.Conditions
	if conditions.NotBefore != "" {
		nb, err := parseSAMLTime(conditions.NotBefore)
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: invalid NotBefore timestamp: %v", err))
		}
		if now.Add(clockSkew).Before(nb) {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml assertion not yet valid (NotBefore: %s)", conditions.NotBefore))
		}
	}
	if conditions.NotOnOrAfter != "" {
		na, err := parseSAMLTime(conditions.NotOnOrAfter)
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: invalid NotOnOrAfter timestamp: %v", err))
		}
		if now.Add(-clockSkew).After(na) {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml assertion expired (NotOnOrAfter: %s)", conditions.NotOnOrAfter))
		}
	}

	// 4. Validate AudienceRestriction: at least one, and each must list us.
	if len(conditions.AudienceRestrictions) == 0 {
		return nil, errs.FailureError("sso: saml assertion has no AudienceRestriction")
	}
	for _, restriction := range conditions.AudienceRestrictions {
		found := false
		for _, aud := range restriction.Audiences {
			if strings.TrimSpace(aud) == cfg.EntityID {
				found = true
			}
		}
		if !found {
			return nil, errs.FailureError(fmt.Sprintf("sso: audience mismatch: expected %q, got %q", cfg.EntityID, restriction.Audiences))
		}
	}

	// 5. Bearer subject confirmation bound to this ACS and request.
	var confirmedUntil time.Time
	for _, sc := range assertion.Subject.SubjectConfirmations {
		data := sc.Data
		if sc.Method != samlBearer || data.Recipient != cfg.ACSURL || data.NotOnOrAfter == "" {
			continue
		}
		if data.InResponseTo != requestID {
			continue
		}
		na, err := parseSAMLTime(data.NotOnOrAfter)
		if err != nil || now.Add(-clockSkew).After(na) {
			continue
		}
		if data.NotBefore != "" {
			nb, err := parseSAMLTime(data.NotBefore)
			if err != nil || now.Add(clockSkew).Before(nb) {
				continue
			}
		}
		confirmedUntil = na
		break
	}
	if confirmedUntil.IsZero() {
		return nil, errs.FailureError("sso: no valid bearer SubjectConfirmation for this ACS URL and request")
	}

	// 6. One-time use: remember the assertion ID until it expires.
	// Follow the strictest expiry between SubjectConfirmation and Conditions.
	expiry := confirmedUntil
	if conditions.NotOnOrAfter != "" {
		if na, err := parseSAMLTime(conditions.NotOnOrAfter); err == nil && !na.IsZero() && na.Before(expiry) {
			expiry = na
		}
	}

	spID := cfg.EntityID
	if spID == "" {
		spID = cfg.ACSURL
	}
	replayKey := cfg.IdPEntityID + "|" + spID + "|" + assertion.ID

	if cfg.RequireSharedReplayStore && cfg.ReplayStore == nil {
		return nil, errs.UsageError("sso: saml replay protection requires a shared ReplayStore when RequireSharedReplayStore is enabled (process-local cache refused)")
	}

	ttl := expiry.Add(clockSkew).Sub(now)
	if ttl < time.Second {
		ttl = time.Second
	}

	if cfg.ReplayStore != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		fresh, err := cfg.ReplayStore.ClaimOnce(ctx, "saml-replay:"+replayKey, ttl)
		cancel()
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml replay store unavailable: %v", err))
		}
		if !fresh {
			return nil, errs.FailureError("sso: saml assertion has already been used")
		}
	} else {
		cache := cfg.ReplayCache
		if cache == nil {
			cache = defaultSAMLReplayCache
		}
		fresh, err := cache.claim(replayKey, expiry.Add(clockSkew), now)
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml replay cache failure: %v", err))
		}
		if !fresh {
			return nil, errs.FailureError("sso: saml assertion has already been used")
		}
	}

	// 7. Extract Claims
	if strings.TrimSpace(assertion.Subject.NameID) == "" {
		return nil, errs.FailureError("sso: saml assertion has no subject NameID")
	}
	user := &SAMLUser{
		NameID:     strings.TrimSpace(assertion.Subject.NameID),
		Email:      strings.TrimSpace(assertion.Subject.NameID),
		Attributes: make(map[string][]string),
	}

	for _, attr := range assertion.AttributeStatement.Attributes {
		user.Attributes[attr.Name] = attr.Values
		nameLower := strings.ToLower(attr.Name)
		if len(attr.Values) > 0 {
			val := attr.Values[0]
			if strings.Contains(nameLower, "email") || strings.Contains(nameLower, "mail") {
				user.Email = val
			} else if strings.Contains(nameLower, "firstname") || strings.Contains(nameLower, "givenname") {
				user.FirstName = val
			} else if strings.Contains(nameLower, "lastname") || strings.Contains(nameLower, "surname") {
				user.LastName = val
			}
		}
	}

	return user, nil
}

// samlVerified describes a document whose signatures verified.
type samlVerified struct {
	assertionID     string
	responseSigned  bool
	assertionSigned bool
}

// verifySAMLDocument enforces the document shape that keeps the signature
// view and the claim view on the same elements, then verifies every
// signature. Comments, CDATA and DTDs are refused outright: they enable
// text-node truncation and entity tricks against SAML consumers, and real
// IdPs do not emit them.
func verifySAMLDocument(doc []byte, pub *rsa.PublicKey, allowSHA1 bool) (*samlVerified, error) {
	if strings.Contains(string(doc), "<!") {
		return nil, errs.FailureError("sso: saml response must not contain comments, CDATA or DTDs")
	}
	root, err := parseXMLTree(doc)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: parse saml xml: %v", err))
	}
	if !root.is(nsSAMLP, "Response") {
		return nil, errs.FailureError("sso: document element is not a samlp:Response")
	}

	var (
		assertions, signatures []*xmlNode
		responses, signedInfos int
		ids                    = map[string]int{}
		shapeErr               error
	)
	root.walkElements(func(n *xmlNode) {
		switch n.local {
		case "Assertion", "EncryptedAssertion":
			assertions = append(assertions, n)
		case "Signature":
			signatures = append(signatures, n)
		case "SignedInfo":
			signedInfos++
		case "Response":
			responses++
		}
		for _, a := range n.attrs {
			if strings.ContainsAny(a.value, "<>") {
				shapeErr = errors.New("sso: saml attribute values must not contain markup")
			}
			if a.prefix == "" && (a.local == "ID" || a.local == "Id" || a.local == "id") {
				ids[a.value]++
			}
		}
		for _, c := range n.children {
			if c.kind == xmlProcInst || c.kind == xmlComment {
				shapeErr = errors.New("sso: saml response must not contain comments or processing instructions")
			}
		}
	})
	if shapeErr != nil {
		return nil, errs.FailureError(shapeErr.Error())
	}
	if responses != 1 {
		return nil, errs.FailureError("sso: saml response must contain exactly one Response element")
	}
	if len(assertions) != 1 {
		return nil, errs.FailureError(fmt.Sprintf("sso: saml response must contain exactly one Assertion element (found %d)", len(assertions)))
	}
	assertion := assertions[0]
	if !assertion.is(nsSAML, "Assertion") {
		return nil, errs.FailureError("sso: encrypted or foreign assertions are not supported")
	}
	if assertion.parent != root {
		return nil, errs.FailureError("sso: the assertion must be a direct child of the Response")
	}
	for id, n := range ids {
		if n > 1 {
			return nil, errs.FailureError(fmt.Sprintf("sso: duplicate ID %q in saml response", id))
		}
	}
	if len(signatures) == 0 {
		return nil, errs.FailureError("sso: saml response or assertion is unsigned")
	}
	if signedInfos != len(signatures) {
		return nil, errs.FailureError("sso: every SignedInfo must belong to its own Signature")
	}

	out := &samlVerified{}
	out.assertionID, _ = assertion.attr("ID")
	for _, sig := range signatures {
		if !sig.is(nsDSig, "Signature") {
			return nil, errs.FailureError("sso: Signature element outside the XML-DSig namespace")
		}
		switch sig.parent {
		case root:
			if out.responseSigned {
				return nil, errs.FailureError("sso: the Response carries more than one Signature")
			}
			out.responseSigned = true
		case assertion:
			if out.assertionSigned {
				return nil, errs.FailureError("sso: the Assertion carries more than one Signature")
			}
			out.assertionSigned = true
		default:
			return nil, errs.FailureError("sso: a Signature may only sign the Response or the Assertion")
		}
	}
	// Every signature present must verify; at least one covers the
	// assertion, since either it or its Response is signed.
	for _, sig := range signatures {
		if err := verifyEnvelopedSignature(sig, pub, allowSHA1); err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: %s signature: %v", sig.parent.local, err))
		}
	}
	return out, nil
}

func getIDPCertificate(cfg SAMLConfig) (*x509.Certificate, error) {
	if cfg.IdPCertificate != "" {
		return parseX509Cert(cfg.IdPCertificate)
	}
	if cfg.IdPMetadata != "" {
		return extractCertFromMetadata(cfg.IdPMetadata)
	}
	return nil, errs.FailureError("sso: IdP certificate must be configured for signature verification")
}

func parseX509Cert(certStr string) (*x509.Certificate, error) {
	certStr = strings.TrimSpace(certStr)
	var der []byte
	if strings.Contains(certStr, "-----BEGIN") {
		block, _ := pem.Decode([]byte(certStr))
		if block == nil {
			return nil, errs.UsageError("sso: invalid PEM certificate block")
		}
		der = block.Bytes
	} else {
		clean := strings.Join(strings.Fields(certStr), "")
		b, err := base64.StdEncoding.DecodeString(clean)
		if err != nil {
			return nil, errs.UsageError(fmt.Sprintf("sso: invalid base64 certificate: %v", err))
		}
		der = b
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, errs.UsageError(fmt.Sprintf("sso: parse x509 certificate: %v", err))
	}
	return cert, nil
}

func extractCertFromMetadata(metadataXML string) (*x509.Certificate, error) {
	for _, tag := range []string{"X509Certificate", "ds:X509Certificate"} {
		startTag := "<" + tag + ">"
		endTag := "</" + tag + ">"
		start := strings.Index(metadataXML, startTag)
		if start != -1 {
			end := strings.Index(metadataXML[start:], endTag)
			if end != -1 {
				certContent := metadataXML[start+len(startTag) : start+end]
				return parseX509Cert(certContent)
			}
		}
	}
	return nil, errs.UsageError("sso: no X509Certificate found in IdP metadata")
}

func removeSignatureElement(xmlStr string) string {
	for _, tag := range []string{"Signature", "ds:Signature"} {
		startTag := "<" + tag
		endTag := "</" + tag + ">"
		for {
			start := strings.Index(xmlStr, startTag)
			if start == -1 {
				break
			}
			end := strings.Index(xmlStr[start:], endTag)
			if end == -1 {
				break
			}
			xmlStr = xmlStr[:start] + xmlStr[start+end+len(endTag):]
		}
	}
	return xmlStr
}

func parseSAMLTime(s string) (time.Time, error) {
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse SAML timestamp %q", s)
}
