"""Regenerates c14n/vectors.json with lxml (libxml2's C14N implementation).

python3 -m venv /tmp/v && /tmp/v/bin/pip install lxml && /tmp/v/bin/python gen.py
Each case canonicalises the first element with the given local name using
Exclusive XML Canonicalization, optionally with comments and an
InclusiveNamespaces PrefixList.

lxml silently drops PrefixList entries that are not interned in the
document's dictionary, which includes "#default", so the #default token is
not covered here; the signed fixture default-inclusive-assertion-signed.xml
(made by xmlsec1, which calls libxml2's C14N directly) covers it instead.
"""
import json, os
from lxml import etree

DOCS = {
    "nested-ns": """<r:Root xmlns:r="urn:r" xmlns:a="urn:a" xmlns:b="urn:b" xmlns="urn:default" xmlns:unused="urn:unused">
  <a:Apex b:attr="2" attr="1" a:z="&quot;q&quot;" xml:lang="en">
    <Child xmlns:c="urn:c" c:x="y">text &amp; &lt;more&gt;</Child>
    <b:Other/>
    <NoNS xmlns="">plain<!-- note --><?pi data?></NoNS>
    <r:Deep><a:Leaf a:k="v	tab"/></r:Deep>
  </a:Apex>
</r:Root>""",
    "default-redeclared": """<Root xmlns="urn:one"><Apex xmlns="urn:two"><In xmlns="urn:one">x</In><In2 xmlns="">y</In2></Apex></Root>""",
    "saml-like": """<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" ID="r1"><saml:Assertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="a1"><saml:AttributeStatement><saml:Attribute Name="n"><saml:AttributeValue xsi:type="xs:string">v</saml:AttributeValue></saml:Attribute></saml:AttributeStatement></saml:Assertion></samlp:Response>""",
    "attr-sorting": """<Root xmlns:z="urn:a" xmlns:a="urn:z"><Apex z:b="1" a:a="2" b="3" a="4" xml:space="preserve" z:a="5">&#xD;crlf&#13;</Apex></Root>""",
    "empty-and-whitespace": """<Root>
<Apex   b = 'single "quote"'   a="x&#x9;y&#xA;z" >
   <E/>   <F></F>
</Apex>
</Root>""",
}

CASES = []
for doc_name, doc in DOCS.items():
    for apex in ["Apex", "Assertion", "Root", "AttributeValue"]:
        tree = etree.fromstring(doc.encode())
        found = [e for e in tree.iter() if isinstance(e.tag, str) and etree.QName(e).localname == apex]
        if not found:
            continue
        el = found[0]
        for comments in (False, True):
            for prefixes in ([], ["xs"], ["b", "unused"], ["a", "xsi"]):
                out = etree.tostring(el, method="c14n", exclusive=True, with_comments=comments,
                                     inclusive_ns_prefixes=prefixes or None)
                CASES.append({"doc": doc_name, "apex": apex, "comments": comments,
                              "prefixes": " ".join(prefixes), "want": out.decode()})

here = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(here, "vectors.json"), "w") as f:
    json.dump({"docs": DOCS, "cases": CASES}, f, indent=1, ensure_ascii=False)
print(len(CASES), "vectors")
