// Package html is Krewire's first-party HTML tokenizer, parser and renderer,
// built only on the standard library.
//
// It covers what Krewire libraries need from HTML: tokenizing markup,
// parsing documents and body fragments into a node tree, walking and
// editing that tree, and rendering it back. Its types and function names
// follow the subset of golang.org/x/net/html that Krewire used, so call
// sites read the same; Node has no DataAtom field, compare Data instead.
//
// The tokenizer and tree builder follow the WHATWG HTML parsing algorithm:
// script-data escaping, RCDATA and raw text, CDATA in foreign content,
// character references (via the standard library's html.UnescapeString,
// with the attribute-value rules for legacy references), every insertion
// mode including tables, templates and framesets, the adoption agency
// algorithm, active formatting reconstruction, foster parenting, quirks
// mode, and SVG/MathML foreign content. Scripting is treated as enabled
// (noscript content is raw text). Like the parser it replaces, Parse
// rejects documents nested deeper than 512 elements, and Render escapes
// raw-text content placed under foreign elements so that its output cannot
// re-parse into different markup.
//
// The package reproduces the behaviour of golang.org/x/net/html: its API
// shape, method names and data tables follow that package, and it was
// differentially tested against it. Those portions are used under the
// BSD-3-Clause license of the Go Authors, reproduced in NOTICE.
package html
