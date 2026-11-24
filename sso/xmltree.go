package sso

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// This file holds a minimal, standard-library XML tree with exact namespace
// prefix tracking, and an Exclusive XML Canonicalization 1.0 serialiser
// (https://www.w3.org/TR/xml-exc-c14n/) over it. encoding/xml's Token
// rewrites prefixes into namespace URIs, which loses the information
// canonicalization needs, so the tree is built from RawToken and namespace
// scoping is resolved here.

const (
	nsXML   = "http://www.w3.org/XML/1998/namespace"
	nsDSig  = "http://www.w3.org/2000/09/xmldsig#"
	nsExcC  = "http://www.w3.org/2001/10/xml-exc-c14n#"
	nsSAML  = "urn:oasis:names:tc:SAML:2.0:assertion"
	nsSAMLP = "urn:oasis:names:tc:SAML:2.0:protocol"

	algExcC14N             = "http://www.w3.org/2001/10/xml-exc-c14n#"
	algExcC14NWithComments = "http://www.w3.org/2001/10/xml-exc-c14n#WithComments"
	algEnvelopedSignature  = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
)

type xmlNodeKind int

const (
	xmlElement xmlNodeKind = iota
	xmlText
	xmlComment
	xmlProcInst
)

type xmlAttr struct {
	prefix, local, value string
}

// xmlNode is an element, text, comment or processing-instruction node.
type xmlNode struct {
	kind   xmlNodeKind
	prefix string
	local  string
	// attrs are the element's ordinary attributes in document order.
	attrs []xmlAttr
	// scope maps every in-scope prefix ("" for the default namespace) to
	// its namespace URI, including bindings inherited from ancestors.
	scope    map[string]string
	parent   *xmlNode
	children []*xmlNode
	// text is the character data or comment text; for a processing
	// instruction it holds the instruction data and target the name.
	text   string
	target string
	// Byte offsets into the parsed document: the end of the start tag and
	// the end of the end tag (equal for an empty-element tag).
	startTagEnd, end int64
}

// space returns the element's namespace URI.
func (n *xmlNode) space() string { return n.scope[n.prefix] }

// is reports whether n is an element with the given namespace and local name.
func (n *xmlNode) is(space, local string) bool {
	return n != nil && n.kind == xmlElement && n.local == local && n.space() == space
}

// attrSpace returns the namespace URI of an attribute of n.
func (n *xmlNode) attrSpace(a xmlAttr) string {
	switch a.prefix {
	case "":
		return ""
	case "xml":
		return nsXML
	}
	return n.scope[a.prefix]
}

// attr returns the value of the unqualified attribute name.
func (n *xmlNode) attr(name string) (string, bool) {
	for _, a := range n.attrs {
		if a.prefix == "" && a.local == name {
			return a.value, true
		}
	}
	return "", false
}

// elements returns the element children of n.
func (n *xmlNode) elements() []*xmlNode {
	var out []*xmlNode
	for _, c := range n.children {
		if c.kind == xmlElement {
			out = append(out, c)
		}
	}
	return out
}

// textContent concatenates every descendant text node.
func (n *xmlNode) textContent() string {
	var sb strings.Builder
	var walk func(*xmlNode)
	walk = func(x *xmlNode) {
		for _, c := range x.children {
			switch c.kind {
			case xmlText:
				sb.WriteString(c.text)
			case xmlElement:
				walk(c)
			}
		}
	}
	walk(n)
	return sb.String()
}

// walkElements visits n and every descendant element in document order.
func (n *xmlNode) walkElements(fn func(*xmlNode)) {
	if n.kind != xmlElement {
		return
	}
	fn(n)
	for _, c := range n.children {
		c.walkElements(fn)
	}
}

// parseXMLTree parses doc into an element tree. It rejects DTDs and other
// directives, unbound prefixes, duplicate attributes and anything other
// than a single document element. Comments and processing instructions
// inside the document element are kept as nodes.
func parseXMLTree(doc []byte) (*xmlNode, error) {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.Strict = true
	var (
		root  *xmlNode
		stack []*xmlNode
	)
	for {
		start := dec.InputOffset()
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		var parent *xmlNode
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if parent == nil && root != nil {
				return nil, errors.New("xml: more than one document element")
			}
			n, err := newElementNode(t, parent, doc[start:dec.InputOffset()])
			if err != nil {
				return nil, err
			}
			n.startTagEnd = dec.InputOffset()
			if parent == nil {
				root = n
			} else {
				parent.children = append(parent.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			if parent == nil || parent.prefix != t.Name.Space || parent.local != t.Name.Local {
				return nil, fmt.Errorf("xml: unexpected end element </%s>", qualifiedName(t.Name.Space, t.Name.Local))
			}
			parent.end = dec.InputOffset()
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if parent == nil {
				if len(bytes.TrimSpace(t)) != 0 {
					return nil, errors.New("xml: character data outside the document element")
				}
				continue
			}
			if k := len(parent.children); k > 0 && parent.children[k-1].kind == xmlText {
				parent.children[k-1].text += string(t)
				continue
			}
			parent.children = append(parent.children, &xmlNode{kind: xmlText, text: string(t), parent: parent})
		case xml.Comment:
			if parent != nil {
				parent.children = append(parent.children, &xmlNode{kind: xmlComment, text: string(t), parent: parent})
			}
		case xml.ProcInst:
			if parent != nil {
				parent.children = append(parent.children, &xmlNode{kind: xmlProcInst, target: t.Target, text: string(t.Inst), parent: parent})
			} else if t.Target != "xml" || root != nil || start != 0 {
				return nil, errors.New("xml: processing instruction outside the document element")
			}
		case xml.Directive:
			return nil, errors.New("xml: DTDs and other directives are not accepted")
		}
	}
	if len(stack) != 0 {
		return nil, errors.New("xml: unexpected end of document")
	}
	if root == nil {
		return nil, errors.New("xml: no document element")
	}
	return root, nil
}

// newElementNode builds an element node from a raw start tag, resolving
// namespace declarations against parent's scope. rawTag holds the tag's
// source bytes, used for attribute-value whitespace normalisation.
func newElementNode(t xml.StartElement, parent *xmlNode, rawTag []byte) (*xmlNode, error) {
	n := &xmlNode{kind: xmlElement, prefix: t.Name.Space, local: t.Name.Local, parent: parent}
	scope := map[string]string{}
	if parent != nil {
		for k, v := range parent.scope {
			scope[k] = v
		}
	}
	// XML 1.0 §3.3.3: literal tab, CR and LF in attribute values become
	// spaces while character references keep their character. encoding/xml
	// does not normalise and decodes both forms alike, so values are
	// re-read from the raw tag.
	values, err := rawAttrValues(rawTag)
	if err != nil {
		return nil, err
	}
	if len(values) != len(t.Attr) {
		return nil, errors.New("xml: could not read attribute values")
	}
	seen := map[string]bool{}
	for i, a := range t.Attr {
		v := values[i]
		switch {
		case a.Name.Space == "" && a.Name.Local == "xmlns":
			if seen["xmlns"] {
				return nil, errors.New("xml: duplicate default namespace declaration")
			}
			seen["xmlns"] = true
			scope[""] = v
		case a.Name.Space == "xmlns":
			if a.Name.Local == "xml" || a.Name.Local == "xmlns" || v == "" {
				return nil, fmt.Errorf("xml: invalid namespace declaration xmlns:%s", a.Name.Local)
			}
			if seen["xmlns:"+a.Name.Local] {
				return nil, fmt.Errorf("xml: duplicate namespace declaration xmlns:%s", a.Name.Local)
			}
			seen["xmlns:"+a.Name.Local] = true
			scope[a.Name.Local] = v
		default:
			n.attrs = append(n.attrs, xmlAttr{prefix: a.Name.Space, local: a.Name.Local, value: v})
		}
	}
	n.scope = scope
	if n.local == "" || strings.Contains(n.local, ":") {
		return nil, fmt.Errorf("xml: invalid element name %q", qualifiedName(n.prefix, n.local))
	}
	if n.prefix != "" {
		if _, ok := scope[n.prefix]; !ok {
			return nil, fmt.Errorf("xml: unbound prefix %q", n.prefix)
		}
	}
	// Attributes are unique by expanded name.
	names := map[string]bool{}
	for _, a := range n.attrs {
		if a.prefix != "" && a.prefix != "xml" {
			if _, ok := scope[a.prefix]; !ok {
				return nil, fmt.Errorf("xml: unbound attribute prefix %q", a.prefix)
			}
		}
		key := n.attrSpace(a) + " " + a.local
		if names[key] {
			return nil, fmt.Errorf("xml: duplicate attribute %q", qualifiedName(a.prefix, a.local))
		}
		names[key] = true
	}
	return n, nil
}

// rawAttrValues returns the normalised values of the attributes in a raw
// start tag, in document order. The tag has already been checked for
// well-formedness by encoding/xml.
func rawAttrValues(tag []byte) ([]string, error) {
	isSpace := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
	i := 1
	for i < len(tag) && !isSpace(tag[i]) && tag[i] != '/' && tag[i] != '>' {
		i++
	}
	var out []string
	for {
		for i < len(tag) && isSpace(tag[i]) {
			i++
		}
		if i >= len(tag) || tag[i] == '/' || tag[i] == '>' {
			return out, nil
		}
		for i < len(tag) && !isSpace(tag[i]) && tag[i] != '=' {
			i++
		}
		for i < len(tag) && isSpace(tag[i]) {
			i++
		}
		if i >= len(tag) || tag[i] != '=' {
			return nil, errors.New("xml: malformed attribute")
		}
		i++
		for i < len(tag) && isSpace(tag[i]) {
			i++
		}
		if i >= len(tag) || (tag[i] != '"' && tag[i] != '\'') {
			return nil, errors.New("xml: malformed attribute")
		}
		quote := tag[i]
		i++
		j := bytes.IndexByte(tag[i:], quote)
		if j < 0 {
			return nil, errors.New("xml: malformed attribute")
		}
		v, err := normalizeAttrValue(string(tag[i : i+j]))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		i += j + 1
	}
}

// normalizeAttrValue applies end-of-line and attribute-value normalisation
// (XML 1.0 §2.11, §3.3.3 for CDATA attributes) and resolves the predefined
// entities and character references.
func normalizeAttrValue(raw string) (string, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(raw)
	if !strings.Contains(raw, "&") {
		return raw, nil
	}
	var sb strings.Builder
	for {
		amp := strings.IndexByte(raw, '&')
		if amp < 0 {
			sb.WriteString(raw)
			return sb.String(), nil
		}
		sb.WriteString(raw[:amp])
		semi := strings.IndexByte(raw[amp:], ';')
		if semi < 0 {
			return "", errors.New("xml: unterminated reference in attribute")
		}
		ref := raw[amp+1 : amp+semi]
		raw = raw[amp+semi+1:]
		switch ref {
		case "lt":
			sb.WriteByte('<')
		case "gt":
			sb.WriteByte('>')
		case "amp":
			sb.WriteByte('&')
		case "apos":
			sb.WriteByte('\'')
		case "quot":
			sb.WriteByte('"')
		default:
			var (
				n   uint64
				err error
			)
			switch {
			case strings.HasPrefix(ref, "#x"):
				n, err = strconv.ParseUint(ref[2:], 16, 32)
			case strings.HasPrefix(ref, "#"):
				n, err = strconv.ParseUint(ref[1:], 10, 32)
			default:
				return "", fmt.Errorf("xml: unknown entity &%s;", ref)
			}
			if err != nil || !utf8.ValidRune(rune(n)) {
				return "", fmt.Errorf("xml: invalid character reference &%s;", ref)
			}
			sb.WriteRune(rune(n))
		}
	}
}

func qualifiedName(prefix, local string) string {
	if prefix == "" {
		return local
	}
	return prefix + ":" + local
}

// c14nOptions selects the Exclusive C14N variant for one serialisation.
type c14nOptions struct {
	withComments bool
	// inclusive lists the InclusiveNamespaces PrefixList; "" stands for
	// "#default".
	inclusive map[string]bool
	// omit is left out of the output together with its subtree (the
	// enveloped-signature transform).
	omit *xmlNode
}

// parsePrefixList reads an InclusiveNamespaces PrefixList attribute.
func parsePrefixList(list string) map[string]bool {
	out := map[string]bool{}
	for _, p := range strings.Fields(list) {
		if p == "#default" {
			p = ""
		}
		out[p] = true
	}
	return out
}

// excC14N returns the exclusive canonical form of the subtree rooted at
// apex (the node-set of apex and its descendants, minus opts.omit).
func excC14N(apex *xmlNode, opts c14nOptions) []byte {
	var buf bytes.Buffer
	writeC14NElement(&buf, apex, map[string]string{}, opts)
	return buf.Bytes()
}

func writeC14NElement(buf *bytes.Buffer, e *xmlNode, rendered map[string]string, opts c14nOptions) {
	// Namespace nodes to output: those visibly utilised by the element or
	// its attributes, plus the in-scope prefixes named in the PrefixList,
	// unless the nearest output ancestor already rendered the same binding.
	candidates := map[string]bool{e.prefix: true}
	for _, a := range e.attrs {
		if a.prefix != "" && a.prefix != "xml" {
			candidates[a.prefix] = true
		}
	}
	for p := range opts.inclusive {
		if _, inScope := e.scope[p]; inScope || p == "" {
			candidates[p] = true
		}
	}
	type nsDecl struct{ prefix, uri string }
	var decls []nsDecl
	next := rendered
	for p := range candidates {
		uri := e.scope[p]
		if p == "xml" || rendered[p] == uri {
			continue
		}
		if p != "" && uri == "" {
			continue
		}
		decls = append(decls, nsDecl{p, uri})
	}
	if len(decls) > 0 {
		next = make(map[string]string, len(rendered)+len(decls))
		for k, v := range rendered {
			next[k] = v
		}
		for _, d := range decls {
			next[d.prefix] = d.uri
		}
	}
	sort.Slice(decls, func(i, j int) bool { return decls[i].prefix < decls[j].prefix })

	attrs := append([]xmlAttr(nil), e.attrs...)
	sort.SliceStable(attrs, func(i, j int) bool {
		si, sj := e.attrSpace(attrs[i]), e.attrSpace(attrs[j])
		if si != sj {
			return si < sj
		}
		return attrs[i].local < attrs[j].local
	})

	name := qualifiedName(e.prefix, e.local)
	buf.WriteByte('<')
	buf.WriteString(name)
	for _, d := range decls {
		if d.prefix == "" {
			buf.WriteString(` xmlns="`)
		} else {
			buf.WriteString(` xmlns:` + d.prefix + `="`)
		}
		writeC14NAttrValue(buf, d.uri)
		buf.WriteByte('"')
	}
	for _, a := range attrs {
		buf.WriteByte(' ')
		buf.WriteString(qualifiedName(a.prefix, a.local))
		buf.WriteString(`="`)
		writeC14NAttrValue(buf, a.value)
		buf.WriteByte('"')
	}
	buf.WriteByte('>')
	for _, c := range e.children {
		switch c.kind {
		case xmlElement:
			if c != opts.omit {
				writeC14NElement(buf, c, next, opts)
			}
		case xmlText:
			writeC14NText(buf, c.text)
		case xmlComment:
			if opts.withComments {
				buf.WriteString("<!--")
				buf.WriteString(c.text)
				buf.WriteString("-->")
			}
		case xmlProcInst:
			buf.WriteString("<?")
			buf.WriteString(c.target)
			if c.text != "" {
				buf.WriteByte(' ')
				buf.WriteString(c.text)
			}
			buf.WriteString("?>")
		}
	}
	buf.WriteString("</")
	buf.WriteString(name)
	buf.WriteByte('>')
}

func writeC14NText(buf *bytes.Buffer, s string) {
	for _, r := range s {
		switch r {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		case '\r':
			buf.WriteString("&#xD;")
		default:
			buf.WriteRune(r)
		}
	}
}

func writeC14NAttrValue(buf *bytes.Buffer, s string) {
	for _, r := range s {
		switch r {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '"':
			buf.WriteString("&quot;")
		case '\t':
			buf.WriteString("&#x9;")
		case '\n':
			buf.WriteString("&#xA;")
		case '\r':
			buf.WriteString("&#xD;")
		default:
			buf.WriteRune(r)
		}
	}
}
