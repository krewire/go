package sso

import "errors"

// CanonicalElementForTest returns the exclusive canonical form of the first
// element named local in doc. With enveloped set, a ds:Signature child of
// that element is left out, as the enveloped-signature transform does.
func CanonicalElementForTest(doc, local string, enveloped bool) ([]byte, error) {
	root, err := parseXMLTree([]byte(doc))
	if err != nil {
		return nil, err
	}
	var target *xmlNode
	root.walkElements(func(n *xmlNode) {
		if target == nil && n.local == local {
			target = n
		}
	})
	if target == nil {
		return nil, errors.New("element not found")
	}
	opts := c14nOptions{}
	if enveloped {
		for _, c := range target.elements() {
			if c.is(nsDSig, "Signature") {
				opts.omit = c
			}
		}
	}
	return excC14N(target, opts), nil
}
