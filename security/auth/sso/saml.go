package sso

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/core/errors"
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
	// pkg.krewire.com/go/security/auth/state) so an assertion is accepted at most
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
