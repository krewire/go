package sso

import (
	"crypto"
	"crypto/hmac"
	"crypto/rsa"
	_ "crypto/sha1" // registers crypto.SHA1 for the opt-in AllowSHA1 path
	_ "crypto/sha256"
	_ "crypto/sha512" // registers crypto.SHA384 and crypto.SHA512
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// XML-DSig algorithm identifiers accepted by the verifier.
const (
	algRSASHA1   = "http://www.w3.org/2000/09/xmldsig#rsa-sha1"
	algRSASHA256 = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	algRSASHA384 = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha384"
	algRSASHA512 = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha512"
	algSHA1      = "http://www.w3.org/2000/09/xmldsig#sha1"
	algSHA256    = "http://www.w3.org/2001/04/xmlenc#sha256"
	algSHA384    = "http://www.w3.org/2001/04/xmldsig-more#sha384"
	algSHA512    = "http://www.w3.org/2001/04/xmlenc#sha512"
)

// signatureHash maps an accepted RSA SignatureMethod URI to its hash.
func signatureHash(uri string, allowSHA1 bool) (crypto.Hash, bool) {
	switch uri {
	case algRSASHA256:
		return crypto.SHA256, true
	case algRSASHA384:
		return crypto.SHA384, true
	case algRSASHA512:
		return crypto.SHA512, true
	case algRSASHA1:
		return crypto.SHA1, allowSHA1
	}
	return 0, false
}

// digestHash maps an accepted DigestMethod URI to its hash.
func digestHash(uri string, allowSHA1 bool) (crypto.Hash, bool) {
	switch uri {
	case algSHA256:
		return crypto.SHA256, true
	case algSHA384:
		return crypto.SHA384, true
	case algSHA512:
		return crypto.SHA512, true
	case algSHA1:
		return crypto.SHA1, allowSHA1
	}
	return 0, false
}

// dsigChildren returns the element children of n, requiring each to be in
// the XML-DSig namespace and rejecting non-whitespace text.
func dsigChildren(n *xmlNode) ([]*xmlNode, error) {
	var out []*xmlNode
	for _, c := range n.children {
		switch c.kind {
		case xmlElement:
			if c.space() != nsDSig {
				return nil, fmt.Errorf("unexpected element %s in ds:%s", c.local, n.local)
			}
			out = append(out, c)
		case xmlText:
			if strings.TrimSpace(c.text) != "" {
				return nil, fmt.Errorf("unexpected text in ds:%s", n.local)
			}
		default:
			return nil, fmt.Errorf("unexpected node in ds:%s", n.local)
		}
	}
	return out, nil
}

// expectNames checks that elements carry exactly the given local names in
// order; a trailing "?" marks an optional element.
func expectNames(parent string, elems []*xmlNode, names ...string) (map[string]*xmlNode, error) {
	got := map[string]*xmlNode{}
	i := 0
	for _, name := range names {
		optional := strings.HasSuffix(name, "?")
		name = strings.TrimSuffix(name, "?")
		if i < len(elems) && elems[i].local == name {
			got[name] = elems[i]
			i++
			continue
		}
		if !optional {
			return nil, fmt.Errorf("ds:%s must contain ds:%s", parent, name)
		}
	}
	if i != len(elems) {
		return nil, fmt.Errorf("unexpected element ds:%s in ds:%s", elems[i].local, parent)
	}
	return got, nil
}

// c14nMethod reads an exclusive canonicalization algorithm (from a
// CanonicalizationMethod or Transform element) and its optional
// InclusiveNamespaces PrefixList.
func c14nMethod(n *xmlNode) (c14nOptions, error) {
	alg, _ := n.attr("Algorithm")
	var opts c14nOptions
	switch alg {
	case algExcC14N:
	case algExcC14NWithComments:
		opts.withComments = true
	default:
		return opts, fmt.Errorf("canonicalization algorithm %q not accepted (exclusive C14N required)", alg)
	}
	for _, c := range n.children {
		switch c.kind {
		case xmlElement:
			if !c.is(nsExcC, "InclusiveNamespaces") || opts.inclusive != nil || len(c.elements()) != 0 {
				return opts, fmt.Errorf("unexpected element %s in canonicalization method", c.local)
			}
			list, _ := c.attr("PrefixList")
			opts.inclusive = parsePrefixList(list)
		case xmlText:
			if strings.TrimSpace(c.text) != "" {
				return opts, errors.New("unexpected text in canonicalization method")
			}
		default:
			return opts, errors.New("unexpected node in canonicalization method")
		}
	}
	return opts, nil
}

// decodeBase64Value decodes base64 element content, ignoring whitespace.
func decodeBase64Value(n *xmlNode) ([]byte, error) {
	if len(n.elements()) != 0 {
		return nil, fmt.Errorf("ds:%s must contain only text", n.local)
	}
	return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(n.textContent()), ""))
}

// verifyEnvelopedSignature checks one enveloped ds:Signature: it must
// contain a single Reference to its parent element ("#" + the parent's ID)
// with the enveloped-signature and exclusive C14N transforms; the digest is
// recomputed over the canonicalised parent (without this signature), and
// the RSA signature over the canonicalised SignedInfo is verified with pub.
// Key material inside the signature (KeyInfo) is ignored.
func verifyEnvelopedSignature(sig *xmlNode, pub *rsa.PublicKey, allowSHA1 bool) error {
	parent := sig.parent
	if parent == nil {
		return errors.New("signature is not enveloped")
	}
	parentID, ok := parent.attr("ID")
	if !ok || parentID == "" {
		return fmt.Errorf("signed element %s has no ID", parent.local)
	}

	sigChildren, err := dsigChildren(sig)
	if err != nil {
		return err
	}
	parts, err := expectNames("Signature", sigChildren, "SignedInfo", "SignatureValue", "KeyInfo?")
	if err != nil {
		return err
	}
	signedInfo := parts["SignedInfo"]

	siChildren, err := dsigChildren(signedInfo)
	if err != nil {
		return err
	}
	si, err := expectNames("SignedInfo", siChildren, "CanonicalizationMethod", "SignatureMethod", "Reference")
	if err != nil {
		return err
	}
	siC14N, err := c14nMethod(si["CanonicalizationMethod"])
	if err != nil {
		return err
	}
	if len(si["SignatureMethod"].children) != 0 {
		return errors.New("ds:SignatureMethod must be empty")
	}
	sigAlg, _ := si["SignatureMethod"].attr("Algorithm")
	sigHash, ok := signatureHash(sigAlg, allowSHA1)
	if !ok {
		return fmt.Errorf("signature algorithm %q not accepted", sigAlg)
	}

	ref := si["Reference"]
	uri, ok := ref.attr("URI")
	if !ok || uri != "#"+parentID {
		return fmt.Errorf("signature reference %q does not name its parent %s %q", uri, parent.local, parentID)
	}
	refChildren, err := dsigChildren(ref)
	if err != nil {
		return err
	}
	rp, err := expectNames("Reference", refChildren, "Transforms", "DigestMethod", "DigestValue")
	if err != nil {
		return err
	}
	transforms, err := dsigChildren(rp["Transforms"])
	if err != nil {
		return err
	}
	if len(transforms) != 2 || transforms[0].local != "Transform" || transforms[1].local != "Transform" {
		return errors.New("reference must use exactly the enveloped-signature and exclusive C14N transforms")
	}
	if alg, _ := transforms[0].attr("Algorithm"); alg != algEnvelopedSignature || len(transforms[0].children) != 0 {
		return fmt.Errorf("first transform must be enveloped-signature, got %q", alg)
	}
	refC14N, err := c14nMethod(transforms[1])
	if err != nil {
		return err
	}
	// A bare-name XPointer ("#id") selects the element without comments,
	// whichever exclusive C14N variant follows (XML-DSig §4.3.3.3).
	refC14N.withComments = false
	refC14N.omit = sig

	if len(rp["DigestMethod"].children) != 0 {
		return errors.New("ds:DigestMethod must be empty")
	}
	digestAlg, _ := rp["DigestMethod"].attr("Algorithm")
	dHash, ok := digestHash(digestAlg, allowSHA1)
	if !ok {
		return fmt.Errorf("digest algorithm %q not accepted", digestAlg)
	}
	wantDigest, err := decodeBase64Value(rp["DigestValue"])
	if err != nil || len(wantDigest) == 0 {
		return errors.New("invalid digest value")
	}
	sigValue, err := decodeBase64Value(parts["SignatureValue"])
	if err != nil || len(sigValue) == 0 {
		return errors.New("invalid signature value")
	}

	// SignedInfo first: nothing it says is trusted until it verifies.
	h := sigHash.New()
	h.Write(excC14N(signedInfo, siC14N))
	if err := rsa.VerifyPKCS1v15(pub, sigHash, h.Sum(nil), sigValue); err != nil {
		return fmt.Errorf("invalid cryptographic signature: %w", err)
	}

	d := dHash.New()
	d.Write(excC14N(parent, refC14N))
	if !hmac.Equal(d.Sum(nil), wantDigest) {
		return fmt.Errorf("digest mismatch: signed %s has been altered", parent.local)
	}
	return nil
}
