# Package: `yaml` (YAML Decoder and Encoder)

`pkg.krewire.com/go/core/yaml` decodes and encodes YAML with the standard library only. It replaced `gopkg.in/yaml.v3`
in Krewire in December 2026 ([krewire/go#859](https://github.com/krewire/go/issues/859)).

## Scope

- **Syntax**: block mappings and sequences (including indentless sequences and `? key` explicit entries), flow
  collections, plain, single- and double-quoted scalars with all escapes, literal and folded block scalars with
  indentation and chomping indicators, comments, and multi-document streams with `---` and `...`.
- **Resolution**: the YAML 1.2 core schema as `yaml.v3` applies it: null, booleans, integers (decimal, `0x`, `0o`,
  `0b`, legacy `0777`, `_` separators), floats including `.inf` and `.nan`, and timestamps.
- **Decoding**: `Unmarshal` and `Decoder` (with `KnownFields`) fill structs (`yaml:"name,omitempty,inline"` tags), maps,
  slices, arrays, pointers, `any`, `time.Time`, `time.Duration`, `encoding.TextUnmarshaler` and `Unmarshaler`, or a
  `*Node` tree with `Kind`, `Style`, `Tag`, `Value`, `Content`, `Line` and `Column`. Type errors are collected in a
  `*TypeError` while the rest of the value decodes; every error names its line.
- **Encoding**: `Marshal` writes block YAML byte-for-byte like `yaml.v3`: four-space indentation, natural key order,
  quoting only where a string would read as another value, literal block scalars for multi-line strings.

## Not supported

Anchors and aliases, tags, merge keys (`<<`), directives, explicit keys inside flow collections, empty mapping keys and
the line breaks U+0085, U+2028 and U+2029 fail with an error that names the feature. `Marshal` rejects the `,flow` tag
flag and strings that are not valid UTF-8. No Krewire input uses any of these.

## Verification

`testdata/differential.golden.gz` holds the results `yaml.v3` v3.0.1 produced for about 1,900 documents (the YAML files,
frontmatter and Go string literals of the public Krewire repositories, plus generated and mutated documents) and 1,400
strings to marshal: decoded values, node trees, typed decoding errors and `Marshal` output. `differential_test.go`
checks the package against them, so `yaml.v3` is not a dependency. The few known differences only concern input that is
already broken and are listed in the package documentation. The rules derived from `yaml.v3` and libyaml are used under
their MIT and Apache-2.0 licenses, reproduced in `core/yaml/NOTICE`.

## Layering

Layer 1, standard library only. Importers: `config`, `internal/devtools/toolchain/projctx`, `runtime/workgraph`,
`web/assets`, `web/docs`, `web/i18n` and `web/server/ssg`. `kiw` keeps its own YAML reader, which has different
semantics and a public `YAMLUnmarshaler` hook.
