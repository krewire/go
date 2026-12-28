# Package: `html` (HTML Tokenizer, Parser and Renderer)

`pkg.krewire.com/go/core/html` tokenizes, parses and renders HTML with the standard library only. It replaced
`golang.org/x/net/html` (and `html/atom`) in Krewire in December 2026 ([krewire/go#859](https://github.com/krewire/go/issues/859)).

## Scope

- **Tokenizer**: `NewTokenizer` with `Next`, `Token`, `Text`, `Err`, `AllowCDATA` and `NextIsNotRawText`; `Token`,
  `TokenType` and `Attribute`; raw text, RCDATA, CDATA and character references; `EscapeString` and `UnescapeString`.
- **Tree builder**: `Parse` and `ParseFragment` follow the WHATWG parsing algorithm, including every insertion mode, the
  adoption agency algorithm, foster parenting, templates, quirks mode and SVG/MathML foreign content. Scripting is
  treated as enabled.
- **Tree**: `Node` with `Type`, `Data`, `Namespace`, `Attr` and the parent, child and sibling links, edited with
  `AppendChild`, `InsertBefore` and `RemoveChild`.
- **Renderer**: `Render` writes a tree back to HTML and escapes raw-text content under foreign elements so that the
  output re-parses into the same tree.

## Differences from `golang.org/x/net/html`

The API follows the subset of `x/net/html` that Krewire used, so call sites read the same. `Node` has no `DataAtom`
field and there is no `atom` package: compare `Node.Data` with the lower-case tag name instead.

## Verification

A differential harness compared the package with `x/net/html` on 1,806 HTML files from the Krewire repositories and on
2.4 million generated inputs, with no remaining difference; `zgolden_test.go` keeps representative trees as fixed
expectations. The portions derived from `x/net/html` are used under its BSD-3-Clause license, reproduced in
`core/html/NOTICE`.

## Layering

Layer 1, standard library only. Importers: `runtime/wasm/mount`, `security/http`, `testing`, `testing/browser`,
`web/markdown` and `web/server/ssg`.
