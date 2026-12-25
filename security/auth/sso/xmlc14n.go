package sso

import (
	"bytes"
	"sort"
)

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
