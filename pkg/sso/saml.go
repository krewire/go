package sso

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/krewire/krewire/packages/errs"
)

// SAMLConfig defines Service Provider and Identity Provider metadata for SAML 2.0.
type SAMLConfig struct {
	EntityID    string // e.g. "https://auth.krewire.com/saml/metadata"
	ACSURL      string // Assertion Consumer Service URL: "https://auth.krewire.com/saml/acs"
	Certificate string // SP X.509 Certificate (PEM or base64)
	IdPMetadata string // Identity Provider metadata XML or URL
}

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

type samlResponseXML struct {
	XMLName   xml.Name `xml:"Response"`
	Assertion struct {
		Subject struct {
			NameID string `xml:"NameID"`
		} `xml:"Subject"`
		AttributeStatement struct {
			Attributes []struct {
				Name   string   `xml:"Name,attr"`
				Values []string `xml:"AttributeValue"`
			} `xml:"Attribute"`
		} `xml:"AttributeStatement"`
	} `xml:"Assertion"`
}

// ParseSAMLResponse decodes and extracts user claims from an incoming Base64-encoded SAMLResponse.
func ParseSAMLResponse(rawBase64 string) (*SAMLUser, error) {
	xmlBytes, err := base64.StdEncoding.DecodeString(rawBase64)
	if err != nil {
		return nil, errs.UsageError("sso: invalid base64 saml response")
	}

	var resp samlResponseXML
	if err := xml.Unmarshal(xmlBytes, &resp); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: parse saml xml: %v", err))
	}

	user := &SAMLUser{
		NameID:     resp.Assertion.Subject.NameID,
		Email:      resp.Assertion.Subject.NameID,
		Attributes: make(map[string][]string),
	}

	for _, attr := range resp.Assertion.AttributeStatement.Attributes {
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
