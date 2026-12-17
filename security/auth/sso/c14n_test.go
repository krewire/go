package sso

import (
	"encoding/json"
	"os"
	"testing"
)

// TestExcC14N_MatchesLibxml2 compares the canonicaliser with vectors produced
// by lxml/libxml2's Exclusive C14N (testdata/c14n/gen.py): nested and
// re-declared namespaces, xmlns="" undeclaration, InclusiveNamespaces
// PrefixList (including #default), attribute ordering by namespace URI,
// escaping, character references, literal whitespace in attribute values,
// empty elements, comments and processing instructions.
func TestExcC14N_MatchesLibxml2(t *testing.T) {
	raw, err := os.ReadFile("testdata/c14n/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Docs  map[string]string `json:"docs"`
		Cases []struct {
			Doc      string `json:"doc"`
			Apex     string `json:"apex"`
			Comments bool   `json:"comments"`
			Prefixes string `json:"prefixes"`
			Want     string `json:"want"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors.Cases) < 50 {
		t.Fatalf("expected the full vector set, got %d cases", len(vectors.Cases))
	}
	for _, c := range vectors.Cases {
		root, err := parseXMLTree([]byte(vectors.Docs[c.Doc]))
		if err != nil {
			t.Fatalf("%s: parse: %v", c.Doc, err)
		}
		var apex *xmlNode
		root.walkElements(func(n *xmlNode) {
			if apex == nil && n.local == c.Apex {
				apex = n
			}
		})
		if apex == nil {
			t.Fatalf("%s: no %s element", c.Doc, c.Apex)
		}
		got := string(excC14N(apex, c14nOptions{withComments: c.Comments, inclusive: parsePrefixList(c.Prefixes)}))
		if got != c.Want {
			t.Errorf("%s/%s comments=%v prefixes=%q:\n got: %s\nwant: %s", c.Doc, c.Apex, c.Comments, c.Prefixes, got, c.Want)
		}
	}
}

func TestParseXMLTree_RejectsMalformedAndDTD(t *testing.T) {
	for name, doc := range map[string]string{
		"dtd":            `<!DOCTYPE r [<!ENTITY e "x">]><r>&e;</r>`,
		"unbound prefix": `<p:r/>`,
		"duplicate attr": `<r xmlns:a="urn:x" xmlns:b="urn:x" a:k="1" b:k="2"/>`,
		"two roots":      `<a/><b/>`,
		"mismatched end": `<a></b>`,
	} {
		if _, err := parseXMLTree([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
