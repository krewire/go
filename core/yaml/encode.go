package yaml

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Marshaler is implemented by types that encode themselves as another
// value.
type Marshaler interface {
	MarshalYAML() (any, error)
}

// IsZeroer is implemented by types that report their own zero value for
// the omitempty flag.
type IsZeroer interface {
	IsZero() bool
}

type encodeError struct{ err error }

// Marshal encodes in as a YAML document in block style with four-space
// indentation, producing the same text as gopkg.in/yaml.v3: map keys in
// natural order, strings quoted only when they would otherwise read as
// another type or break the syntax, multi-line strings as literal block
// scalars. Structs follow the same field rules as Unmarshal; the flow
// flag is not supported.
func Marshal(in any) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			ee, ok := r.(encodeError)
			if !ok {
				panic(r)
			}
			out, err = nil, ee.err
		}
	}()
	root := build(reflect.ValueOf(in))
	e := &emitter{indent: -1, whitespace: true, indention: true}
	e.emitNode(root, true, false, false, false, false)
	e.writeIndent()
	return e.buf, nil
}

func failEncode(format string, args ...any) {
	panic(encodeError{fmt.Errorf("yaml: "+format, args...)})
}

// ---- value to node --------------------------------------------------------

type scalarStyle int

const (
	stylePlain scalarStyle = iota
	styleSingle
	styleDouble
	styleLiteral
)

// enode is a node to emit.
type enode struct {
	kind     Kind
	value    string
	style    scalarStyle
	children []*enode
}

func scalar(s string, style scalarStyle) *enode {
	return &enode{kind: ScalarNode, value: s, style: style}
}

func build(in reflect.Value) *enode {
	if !in.IsValid() || in.Kind() == reflect.Ptr && in.IsNil() {
		return scalar("null", stylePlain)
	}
	switch v := in.Interface().(type) {
	case time.Time:
		return scalar(v.Format(time.RFC3339Nano), stylePlain)
	case *time.Time:
		return scalar(v.Format(time.RFC3339Nano), stylePlain)
	case time.Duration:
		return stringNode(v.String())
	case Marshaler:
		m, err := v.MarshalYAML()
		if err != nil {
			panic(encodeError{err})
		}
		if m == nil {
			return scalar("null", stylePlain)
		}
		return build(reflect.ValueOf(m))
	case encoding.TextMarshaler:
		text, err := v.MarshalText()
		if err != nil {
			panic(encodeError{err})
		}
		return stringNode(string(text))
	case nil:
		return scalar("null", stylePlain)
	}
	switch in.Kind() {
	case reflect.Interface, reflect.Ptr:
		return build(in.Elem())
	case reflect.Map:
		keys := keyList(in.MapKeys())
		sort.Sort(keys)
		n := &enode{kind: MappingNode}
		for _, k := range keys {
			n.children = append(n.children, build(k), build(in.MapIndex(k)))
		}
		return n
	case reflect.Struct:
		return buildStruct(in)
	case reflect.Slice, reflect.Array:
		n := &enode{kind: SequenceNode}
		for i := 0; i < in.Len(); i++ {
			n.children = append(n.children, build(in.Index(i)))
		}
		return n
	case reflect.String:
		return stringNode(in.String())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return scalar(strconv.FormatInt(in.Int(), 10), stylePlain)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return scalar(strconv.FormatUint(in.Uint(), 10), stylePlain)
	case reflect.Float32, reflect.Float64:
		precision := 64
		if in.Kind() == reflect.Float32 {
			precision = 32
		}
		s := strconv.FormatFloat(in.Float(), 'g', -1, precision)
		switch s {
		case "+Inf":
			s = ".inf"
		case "-Inf":
			s = "-.inf"
		case "NaN":
			s = ".nan"
		}
		return scalar(s, stylePlain)
	case reflect.Bool:
		return scalar(strconv.FormatBool(in.Bool()), stylePlain)
	}
	failEncode("cannot marshal type: %s", in.Type())
	return nil
}

func buildStruct(in reflect.Value) *enode {
	sinfo, err := getStructInfo(in.Type())
	if err != nil {
		panic(encodeError{err})
	}
	n := &enode{kind: MappingNode}
	for _, info := range sinfo.FieldsList {
		if info.Flow {
			failEncode("the ,flow flag is not supported (field %q of %s)", info.Key, in.Type())
		}
		var value reflect.Value
		if info.Inline == nil {
			value = in.Field(info.Num)
		} else {
			value = fieldByIndexOrInvalid(in, info.Inline)
			if !value.IsValid() {
				continue
			}
		}
		if info.OmitEmpty && isZero(value) {
			continue
		}
		n.children = append(n.children, stringNode(info.Key), build(value))
	}
	if sinfo.InlineMap >= 0 {
		m := in.Field(sinfo.InlineMap)
		keys := keyList(m.MapKeys())
		sort.Sort(keys)
		for _, k := range keys {
			if _, found := sinfo.FieldsMap[k.String()]; found {
				failEncode("cannot have key %q in inlined map: conflicts with struct field", k.String())
			}
			n.children = append(n.children, build(k), build(m.MapIndex(k)))
		}
	}
	return n
}

func fieldByIndexOrInvalid(v reflect.Value, index []int) reflect.Value {
	for _, num := range index {
		for v.Kind() == reflect.Ptr {
			if v.IsNil() {
				return reflect.Value{}
			}
			v = v.Elem()
		}
		v = v.Field(num)
	}
	return v
}

func isZero(v reflect.Value) bool {
	kind := v.Kind()
	if z, ok := v.Interface().(IsZeroer); ok {
		if (kind == reflect.Ptr || kind == reflect.Interface) && v.IsNil() {
			return true
		}
		return z.IsZero()
	}
	switch kind {
	case reflect.String:
		return v.Len() == 0
	case reflect.Interface, reflect.Ptr:
		return v.IsNil()
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Struct:
		vt := v.Type()
		for i := v.NumField() - 1; i >= 0; i-- {
			if vt.Field(i).PkgPath == "" && !isZero(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return false
}

var base60float = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?$`)

// stringNode chooses the requested style of a string the way yaml.v3
// does: literal when it has a line break, plain when it reads back as the
// same string (also excluding YAML 1.1 booleans and base-60 floats),
// double-quoted otherwise. The emitter may still fall back to quotes.
func stringNode(s string) *enode {
	if !utf8.ValidString(s) {
		failEncode("cannot marshal invalid UTF-8 data as a string")
	}
	if strings.Contains(s, "\n") {
		return scalar(s, styleLiteral)
	}
	tag, _ := resolve("", s)
	plain := tag == strTag && !isOldBool(s)
	if plain && s != "" && strings.IndexByte(s, ':') >= 0 && (s[0] == '+' || s[0] == '-' || s[0] >= '0' && s[0] <= '9') {
		plain = !base60float.MatchString(s)
	}
	if plain {
		return scalar(s, stylePlain)
	}
	return scalar(s, styleDouble)
}

func isOldBool(s string) bool {
	switch s {
	case "y", "Y", "yes", "Yes", "YES", "on", "On", "ON",
		"n", "N", "no", "No", "NO", "off", "Off", "OFF":
		return true
	}
	return false
}

// keyList sorts map keys in yaml.v3's natural order: numbers and booleans
// by value before strings, strings with embedded digit runs compared
// numerically.
type keyList []reflect.Value

func (l keyList) Len() int      { return len(l) }
func (l keyList) Swap(i, j int) { l[i], l[j] = l[j], l[i] }
func (l keyList) Less(i, j int) bool {
	a, b := l[i], l[j]
	ak, bk := a.Kind(), b.Kind()
	for (ak == reflect.Interface || ak == reflect.Ptr) && !a.IsNil() {
		a = a.Elem()
		ak = a.Kind()
	}
	for (bk == reflect.Interface || bk == reflect.Ptr) && !b.IsNil() {
		b = b.Elem()
		bk = b.Kind()
	}
	af, aok := keyFloat(a)
	bf, bok := keyFloat(b)
	if aok && bok {
		if af != bf {
			return af < bf
		}
		if ak != bk {
			return ak < bk
		}
		return numLess(a, b)
	}
	if ak != reflect.String || bk != reflect.String {
		return ak < bk
	}
	ar, br := []rune(a.String()), []rune(b.String())
	digits := false
	for i := 0; i < len(ar) && i < len(br); i++ {
		if ar[i] == br[i] {
			digits = unicode.IsDigit(ar[i])
			continue
		}
		al, bl := unicode.IsLetter(ar[i]), unicode.IsLetter(br[i])
		if al && bl {
			return ar[i] < br[i]
		}
		if al || bl {
			if digits {
				return al
			}
			return bl
		}
		var ai, bi int
		var an, bn int64
		if ar[i] == '0' || br[i] == '0' {
			for j := i - 1; j >= 0 && unicode.IsDigit(ar[j]); j-- {
				if ar[j] != '0' {
					an, bn = 1, 1
					break
				}
			}
		}
		for ai = i; ai < len(ar) && unicode.IsDigit(ar[ai]); ai++ {
			an = an*10 + int64(ar[ai]-'0')
		}
		for bi = i; bi < len(br) && unicode.IsDigit(br[bi]); bi++ {
			bn = bn*10 + int64(br[bi]-'0')
		}
		if an != bn {
			return an < bn
		}
		if ai != bi {
			return ai < bi
		}
		return ar[i] < br[i]
	}
	return len(ar) < len(br)
}

func keyFloat(v reflect.Value) (float64, bool) {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return float64(v.Uint()), true
	case reflect.Bool:
		if v.Bool() {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func numLess(a, b reflect.Value) bool {
	switch a.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() < b.Int()
	case reflect.Float32, reflect.Float64:
		return a.Float() < b.Float()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() < b.Uint()
	case reflect.Bool:
		return !a.Bool() && b.Bool()
	}
	panic(encodeError{errors.New("yaml: internal error: not a number")})
}

// ---- emitter ----------------------------------------------------------------

// emitter writes nodes with the block emitter rules of libyaml as
// gopkg.in/yaml.v3 configures it: best indent 4, unlimited line width,
// Unicode output.
type emitter struct {
	buf        []byte
	column     int
	whitespace bool
	indention  bool
	indent     int
	indents    []int
	flowLevel  int

	rootContext, sequenceContext, mappingContext, simpleKeyContext bool
}

const bestIndent = 4

// scalarInfo is the analysis of a scalar's text.
type scalarInfo struct {
	multiline, flowPlain, blockPlain, singleQuoted, block bool
}

func (e *emitter) put(c byte) {
	e.buf = append(e.buf, c)
	e.column++
}

func (e *emitter) putBreak() {
	e.buf = append(e.buf, '\n')
	e.column = 0
	e.indention = true
}

// write copies one character of s at *i.
func (e *emitter) write(s string, i *int) {
	_, w := utf8.DecodeRuneInString(s[*i:])
	e.buf = append(e.buf, s[*i:*i+w]...)
	e.column++
	*i += w
}

func (e *emitter) writeBreak(s string, i *int) {
	if s[*i] == '\n' {
		e.putBreak()
		*i++
		return
	}
	e.write(s, i)
	e.column = 0
	e.indention = true
}

func (e *emitter) writeIndent() {
	indent := max(e.indent, 0)
	if !e.indention || e.column > indent || e.column == indent && !e.whitespace {
		e.putBreak()
	}
	for e.column < indent {
		e.put(' ')
	}
	e.whitespace = true
}

func (e *emitter) writeIndicator(indicator string, needWhitespace, isWhitespace, isIndention bool) {
	if needWhitespace && !e.whitespace {
		e.put(' ')
	}
	for i := 0; i < len(indicator); {
		e.write(indicator, &i)
	}
	e.whitespace = isWhitespace
	e.indention = e.indention && isIndention
}

func (e *emitter) increaseIndent(flow, inSequenceItem bool) {
	e.indents = append(e.indents, e.indent)
	switch {
	case e.indent < 0:
		if flow {
			e.indent = bestIndent
		} else {
			e.indent = 0
		}
	case inSequenceItem:
		e.indent += 2 // the first indent in a sequence skips "- "
	default:
		e.indent = bestIndent * ((e.indent + bestIndent) / bestIndent)
	}
}

func (e *emitter) popIndent() {
	e.indent = e.indents[len(e.indents)-1]
	e.indents = e.indents[:len(e.indents)-1]
}

// emitNode emits n; inSequenceItem tells whether n is an item of a block
// sequence, which decides how its indentation grows.
func (e *emitter) emitNode(n *enode, root, sequence, mapping, simpleKey, inSequenceItem bool) {
	e.rootContext, e.sequenceContext, e.mappingContext, e.simpleKeyContext = root, sequence, mapping, simpleKey
	switch n.kind {
	case ScalarNode:
		e.emitScalar(n, inSequenceItem)
	case SequenceNode:
		if e.flowLevel > 0 || len(n.children) == 0 {
			e.emitEmptyFlow("[", "]", inSequenceItem)
		} else {
			e.emitBlockSequence(n, inSequenceItem)
		}
	case MappingNode:
		if e.flowLevel > 0 || len(n.children) == 0 {
			e.emitEmptyFlow("{", "}", inSequenceItem)
		} else {
			e.emitBlockMapping(n, inSequenceItem)
		}
	}
}

func (e *emitter) emitEmptyFlow(open, close string, inSequenceItem bool) {
	e.writeIndicator(open, true, true, false)
	e.increaseIndent(true, inSequenceItem)
	e.flowLevel++
	e.flowLevel--
	e.popIndent()
	if e.column == 0 {
		e.writeIndent()
	}
	e.writeIndicator(close, false, false, false)
}

func (e *emitter) emitBlockSequence(n *enode, inSequenceItem bool) {
	e.increaseIndent(false, inSequenceItem)
	for _, item := range n.children {
		e.writeIndent()
		e.writeIndicator("-", true, false, true)
		e.emitNode(item, false, true, false, false, true)
	}
	e.popIndent()
}

func (e *emitter) emitBlockMapping(n *enode, inSequenceItem bool) {
	e.increaseIndent(false, inSequenceItem)
	for i := 0; i < len(n.children); i += 2 {
		key, value := n.children[i], n.children[i+1]
		e.writeIndent()
		if simpleKey(key) {
			e.emitNode(key, false, false, true, true, false)
			e.writeIndicator(":", false, false, false)
		} else {
			e.writeIndicator("?", true, false, true)
			e.emitNode(key, false, false, true, false, false)
			e.writeIndent()
			e.writeIndicator(":", true, false, true)
		}
		e.emitNode(value, false, false, true, false, false)
	}
	e.popIndent()
}

// simpleKey reports whether key can be written as an implicit key.
func simpleKey(key *enode) bool {
	switch key.kind {
	case ScalarNode:
		return !analyze(key.value).multiline && len(key.value) <= 128
	default:
		return len(key.children) == 0
	}
}

func (e *emitter) emitScalar(n *enode, inSequenceItem bool) {
	info := analyze(n.value)
	style := n.style
	if e.simpleKeyContext && info.multiline {
		style = styleDouble
	}
	if style == stylePlain {
		if e.flowLevel > 0 && !info.flowPlain || e.flowLevel == 0 && !info.blockPlain {
			style = styleSingle
		}
		if n.value == "" && (e.flowLevel > 0 || e.simpleKeyContext) {
			style = styleSingle
		}
	}
	if style == styleSingle && !info.singleQuoted {
		style = styleDouble
	}
	if style == styleLiteral && (!info.block || e.flowLevel > 0 || e.simpleKeyContext) {
		style = styleDouble
	}
	e.increaseIndent(true, inSequenceItem)
	switch style {
	case stylePlain:
		e.writePlain(n.value)
	case styleSingle:
		e.writeSingleQuoted(n.value)
	case styleDouble:
		e.writeDoubleQuoted(n.value)
	case styleLiteral:
		e.writeLiteral(n.value)
	}
	e.popIndent()
}

func isBreakAt(s string, i int) bool {
	return s[i] == '\r' || s[i] == '\n' ||
		strings.HasPrefix(s[i:], "\u0085") || strings.HasPrefix(s[i:], "\u2028") || strings.HasPrefix(s[i:], "\u2029")
}

// isPrintableAt reports whether the character at s[i] may appear
// unescaped, using libyaml's definition (which excludes characters outside
// the Basic Multilingual Plane).
func isPrintableAt(s string, i int) bool {
	b := s[i]
	at := func(k int) byte {
		if i+k < len(s) {
			return s[i+k]
		}
		return 0
	}
	return b == 0x0A || b >= 0x20 && b <= 0x7E ||
		b == 0xC2 && at(1) >= 0xA0 ||
		b > 0xC2 && b < 0xED ||
		b == 0xED && at(1) < 0xA0 ||
		b == 0xEE ||
		b == 0xEF && !(at(1) == 0xBB && at(2) == 0xBF) && !(at(1) == 0xBF && (at(2) == 0xBE || at(2) == 0xBF))
}

func isBlankAt(s string, i int) bool {
	return i >= len(s) || s[i] == ' ' || s[i] == '\t' || isBreakAt(s, i)
}

// analyze classifies a scalar's text the way libyaml's emitter does to
// decide which styles can represent it.
func analyze(s string) scalarInfo {
	if s == "" {
		return scalarInfo{blockPlain: true, singleQuoted: true}
	}
	var blockIndicators, flowIndicators, lineBreaks, special, tabs bool
	var leadingSpace, leadingBreak, trailingSpace, trailingBreak, breakSpace, spaceBreak bool
	var previousSpace, previousBreak bool
	if strings.HasPrefix(s, "---") || strings.HasPrefix(s, "...") {
		blockIndicators, flowIndicators = true, true
	}
	precededByWhitespace := true
	for i := 0; i < len(s); {
		_, w := utf8.DecodeRuneInString(s[i:])
		followedByWhitespace := i+w >= len(s) || isBlankAt(s, i+w)
		c := s[i]
		if i == 0 {
			switch c {
			case '#', ',', '[', ']', '{', '}', '&', '*', '!', '|', '>', '\'', '"', '%', '@', '`':
				flowIndicators, blockIndicators = true, true
			case '?', ':':
				flowIndicators = true
				if followedByWhitespace {
					blockIndicators = true
				}
			case '-':
				if followedByWhitespace {
					flowIndicators, blockIndicators = true, true
				}
			}
		} else {
			switch c {
			case ',', '?', '[', ']', '{', '}':
				flowIndicators = true
			case ':':
				flowIndicators = true
				if followedByWhitespace {
					blockIndicators = true
				}
			case '#':
				if precededByWhitespace {
					flowIndicators, blockIndicators = true, true
				}
			}
		}
		if c == '\t' {
			tabs = true
		} else if !isPrintableAt(s, i) {
			special = true
		}
		switch {
		case c == ' ':
			if i == 0 {
				leadingSpace = true
			}
			if i+w == len(s) {
				trailingSpace = true
			}
			if previousBreak {
				breakSpace = true
			}
			previousSpace, previousBreak = true, false
		case isBreakAt(s, i):
			lineBreaks = true
			if i == 0 {
				leadingBreak = true
			}
			if i+w == len(s) {
				trailingBreak = true
			}
			if previousSpace {
				spaceBreak = true
			}
			previousSpace, previousBreak = false, true
		default:
			previousSpace, previousBreak = false, false
		}
		precededByWhitespace = isBlankAt(s, i)
		i += w
	}
	info := scalarInfo{multiline: lineBreaks, flowPlain: true, blockPlain: true, singleQuoted: true, block: true}
	if leadingSpace || leadingBreak || trailingSpace || trailingBreak {
		info.flowPlain, info.blockPlain = false, false
	}
	if trailingSpace {
		info.block = false
	}
	if breakSpace {
		info.flowPlain, info.blockPlain, info.singleQuoted = false, false, false
	}
	if spaceBreak || tabs || special {
		info.flowPlain, info.blockPlain, info.singleQuoted = false, false, false
	}
	if spaceBreak || special {
		info.block = false
	}
	if lineBreaks {
		info.flowPlain, info.blockPlain = false, false
	}
	if flowIndicators {
		info.flowPlain = false
	}
	if blockIndicators {
		info.blockPlain = false
	}
	return info
}

// The writers below never fold lines: yaml.v3 sets an unlimited width.

func (e *emitter) writePlain(s string) {
	if s != "" && !e.whitespace {
		e.put(' ')
	}
	for i := 0; i < len(s); {
		e.write(s, &i)
	}
	if s != "" {
		e.whitespace = false
	}
	e.indention = false
}

func (e *emitter) writeSingleQuoted(s string) {
	e.writeIndicator("'", true, false, false)
	breaks := false
	for i := 0; i < len(s); {
		if isBreakAt(s, i) { // only U+0085, U+2028 and U+2029 get here
			e.writeBreak(s, &i)
			breaks = true
			continue
		}
		if breaks {
			e.writeIndent()
		}
		if s[i] == '\'' {
			e.put('\'')
		}
		e.write(s, &i)
		e.indention = false
		breaks = false
	}
	e.writeIndicator("'", false, false, false)
	e.whitespace = false
	e.indention = false
}

func (e *emitter) writeDoubleQuoted(s string) {
	e.writeIndicator("\"", true, false, false)
	bom := strings.HasPrefix(s, "\uFEFF")
	for i := 0; i < len(s); {
		if !isPrintableAt(s, i) || bom || isBreakAt(s, i) || s[i] == '"' || s[i] == '\\' {
			v, w := utf8.DecodeRuneInString(s[i:])
			i += w
			e.put('\\')
			switch v {
			case 0x00:
				e.put('0')
			case 0x07:
				e.put('a')
			case 0x08:
				e.put('b')
			case 0x09:
				e.put('t')
			case 0x0A:
				e.put('n')
			case 0x0B:
				e.put('v')
			case 0x0C:
				e.put('f')
			case 0x0D:
				e.put('r')
			case 0x1B:
				e.put('e')
			case '"':
				e.put('"')
			case '\\':
				e.put('\\')
			case 0x85:
				e.put('N')
			case 0xA0:
				e.put('_')
			case 0x2028:
				e.put('L')
			case 0x2029:
				e.put('P')
			default:
				digits := 8
				switch {
				case v <= 0xFF:
					e.put('x')
					digits = 2
				case v <= 0xFFFF:
					e.put('u')
					digits = 4
				default:
					e.put('U')
				}
				for k := (digits - 1) * 4; k >= 0; k -= 4 {
					d := byte((v >> uint(k)) & 0x0F)
					if d < 10 {
						e.put('0' + d)
					} else {
						e.put('A' + d - 10)
					}
				}
			}
			continue
		}
		e.write(s, &i)
	}
	e.writeIndicator("\"", false, false, false)
	e.whitespace = false
	e.indention = false
}

func (e *emitter) writeLiteral(s string) {
	e.writeIndicator("|", true, false, false)
	if s != "" && (s[0] == ' ' || isBreakAt(s, 0)) {
		e.writeIndicator(strconv.Itoa(bestIndent), false, false, false)
	}
	if chomp := chompHint(s); chomp != "" {
		e.writeIndicator(chomp, false, false, false)
	}
	e.whitespace = true
	breaks := true
	for i := 0; i < len(s); {
		if isBreakAt(s, i) {
			e.writeBreak(s, &i)
			breaks = true
			continue
		}
		if breaks {
			e.writeIndent()
		}
		e.write(s, &i)
		e.indention = false
		breaks = false
	}
}

// chompHint returns the block scalar chomping indicator for s: "-" without
// a final line break, "+" with more than one (or only a line break), ""
// with exactly one.
func chompHint(s string) string {
	if s == "" {
		return "-"
	}
	i := len(s) - 1
	for s[i]&0xC0 == 0x80 {
		i--
	}
	if !isBreakAt(s, i) {
		return "-"
	}
	if i == 0 {
		return "+"
	}
	i--
	for s[i]&0xC0 == 0x80 {
		i--
	}
	if isBreakAt(s, i) {
		return "+"
	}
	return ""
}
