// Package yaml is Krewire's first-party YAML decoder and encoder, built
// only on the standard library.
//
// It reads the YAML that Krewire projects and libraries use: block
// mappings and sequences (including indentless sequences and "? key"
// explicit entries), flow collections, plain, single- and double-quoted
// scalars with all escapes, literal and folded block scalars with
// indentation and chomping indicators, comments, and streams of several
// documents separated by "---" and "...". Plain scalars resolve with the
// YAML 1.2 core schema as gopkg.in/yaml.v3 applies it (null, booleans,
// integers in decimal, 0x, 0o, 0b and legacy 0777 forms, floats including
// .inf and .nan, and timestamps).
//
// Unmarshal and Decoder decode into structs (`yaml:"name,omitempty,inline"`
// tags), maps, slices, arrays, pointers, any, time.Time, time.Duration,
// encoding.TextUnmarshaler and Unmarshaler, or into a *Node to keep the
// document tree with line and column numbers. Errors name the line they
// refer to. Marshal writes block-style YAML for the same kinds of values.
//
// The package reproduces the behaviour of gopkg.in/yaml.v3 for this subset:
// the same values, node positions, type errors and Marshal output byte for
// byte. testdata/differential.golden.gz holds results recorded from
// yaml.v3 for thousands of documents and strings, and differential_test.go
// checks them. The scanning, decoding and emitting rules follow yaml.v3
// and libyaml, which are used under the licenses reproduced in NOTICE.
//
// Not supported, with an error that says so: anchors and aliases, tags,
// merge keys (<<), directives, explicit keys inside flow collections, empty
// mapping keys, and the line breaks U+0085, U+2028 and U+2029. Marshal
// rejects the flow struct tag flag and strings that are not valid UTF-8
// (which yaml.v3 writes as !!binary). Syntax error messages carry the
// actual line and may be worded differently from yaml.v3's; decoding into
// a non-pointer returns an error where yaml.v3 panics.
//
// Two edge cases differ from yaml.v3, both in input that is already broken.
// Unmarshal checks the whole input for invalid UTF-8 and control
// characters, where yaml.v3 stops checking after the first document. And
// content after a root flow collection or quoted scalar on the same line
// (as in `{}x: y`) can be accepted by one and rejected by the other.
package yaml
