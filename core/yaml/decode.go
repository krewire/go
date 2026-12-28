package yaml

import (
	"encoding"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"sync"
	"time"
)

// Unmarshaler is implemented by types that decode themselves from a node.
type Unmarshaler interface {
	UnmarshalYAML(value *Node) error
}

// A TypeError reports values that could not be decoded into the target
// types. Decoding continues past them, so the target holds every value
// that did decode.
type TypeError struct {
	Errors []string
}

func (e *TypeError) Error() string {
	return fmt.Sprintf("yaml: unmarshal errors:\n  %s", strings.Join(e.Errors, "\n  "))
}

// decodeError aborts decoding; decode recovers it.
type decodeError struct{ err error }

func failf(format string, args ...any) {
	panic(decodeError{fmt.Errorf("yaml: "+format, args...)})
}

// Unmarshal decodes the first document in in into out, which must be a
// non-nil pointer. Values are matched as gopkg.in/yaml.v3 matches them:
// struct fields by their `yaml:"name"` tag or lower-cased name (with
// omitempty and inline flags), maps, slices, arrays, pointers, any (as
// map[string]any, []any, string, int, int64, uint64, float64, bool,
// time.Time or nil), time.Time, time.Duration from strings such as "5s",
// encoding.TextUnmarshaler and Unmarshaler. Decoding into a *Node stores
// the document node. An empty input leaves out unchanged.
func Unmarshal(in []byte, out any) error {
	p, err := newParser(in)
	if err != nil {
		return err
	}
	doc, err := p.next()
	if err != nil || doc == nil {
		return err
	}
	return decodeDocument(doc, out, false)
}

// A Decoder reads successive documents from an input stream.
type Decoder struct {
	r           io.Reader
	p           *parser
	knownFields bool
}

// NewDecoder returns a decoder that reads from r.
func NewDecoder(r io.Reader) *Decoder { return &Decoder{r: r} }

// KnownFields makes Decode fail when a mapping key has no matching field in
// the destination struct.
func (d *Decoder) KnownFields(enable bool) { d.knownFields = enable }

// Decode decodes the next document into v. It returns io.EOF when the
// stream has no more documents.
func (d *Decoder) Decode(v any) error {
	if d.p == nil {
		data, err := io.ReadAll(d.r)
		if err != nil {
			return err
		}
		if d.p, err = newParser(data); err != nil {
			d.p = &parser{err: err}
			return err
		}
	}
	doc, err := d.p.next()
	if err != nil {
		return err
	}
	if doc == nil {
		return io.EOF
	}
	return decodeDocument(doc, v, d.knownFields)
}

func decodeDocument(doc *Node, out any, knownFields bool) (err error) {
	v := reflect.ValueOf(out)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return fmt.Errorf("yaml: decode target must be a non-nil pointer, not %T", out)
	}
	defer func() {
		if r := recover(); r != nil {
			de, ok := r.(decodeError)
			if !ok {
				panic(r)
			}
			err = de.err
		}
	}()
	d := &decoder{knownFields: knownFields, stringMapType: stringMapType, generalMapType: generalMapType}
	d.unmarshal(doc, v.Elem())
	if len(d.terrors) > 0 {
		return &TypeError{d.terrors}
	}
	return nil
}

var (
	nodeType        = reflect.TypeOf(Node{})
	durationType    = reflect.TypeOf(time.Duration(0))
	stringMapType   = reflect.TypeOf(map[string]any{})
	generalMapType  = reflect.TypeOf(map[any]any{})
	ifaceType       = generalMapType.Elem()
	unmarshalerType = reflect.TypeOf((*Unmarshaler)(nil)).Elem()
)

type decoder struct {
	knownFields    bool
	terrors        []string
	stringMapType  reflect.Type
	generalMapType reflect.Type
}

func (d *decoder) terror(n *Node, tag string, out reflect.Value) {
	if n.Tag != "" {
		tag = n.Tag
	}
	value := n.Value
	if tag != seqTag && tag != mapTag {
		if len(value) > 10 {
			value = " `" + value[:7] + "...`"
		} else {
			value = " `" + value + "`"
		}
	}
	d.terrors = append(d.terrors, fmt.Sprintf("line %d: cannot unmarshal %s%s into %s", n.Line, tag, value, out.Type()))
}

func (d *decoder) unmarshal(n *Node, out reflect.Value) bool {
	if out.Type() == nodeType {
		out.Set(reflect.ValueOf(n).Elem())
		return true
	}
	if n.Kind == DocumentNode {
		if len(n.Content) == 1 {
			d.unmarshal(n.Content[0], out)
			return true
		}
		return false
	}
	out, unmarshaled, good := d.prepare(n, out)
	if unmarshaled {
		return good
	}
	switch n.Kind {
	case ScalarNode:
		return d.scalar(n, out)
	case MappingNode:
		return d.mapping(n, out)
	case SequenceNode:
		return d.sequence(n, out)
	}
	failf("cannot decode node with unknown kind %d", n.Kind)
	return false
}

// prepare dereferences (allocating) pointers unless n is null, and runs an
// Unmarshaler when the target implements it.
func (d *decoder) prepare(n *Node, out reflect.Value) (reflect.Value, bool, bool) {
	if n.ShortTag() == nullTag {
		return out, false, false
	}
	for {
		if out.Kind() == reflect.Ptr {
			if out.IsNil() {
				out.Set(reflect.New(out.Type().Elem()))
			}
			out = out.Elem()
			continue
		}
		if out.CanAddr() {
			if u, ok := out.Addr().Interface().(Unmarshaler); ok {
				return out, true, d.callUnmarshaler(n, u)
			}
		}
		return out, false, false
	}
}

func (d *decoder) callUnmarshaler(n *Node, u Unmarshaler) bool {
	err := u.UnmarshalYAML(n)
	var te *TypeError
	if errors.As(err, &te) {
		d.terrors = append(d.terrors, te.Errors...)
		return false
	}
	if err != nil {
		panic(decodeError{err})
	}
	return true
}

func (d *decoder) null(out reflect.Value) bool {
	if out.CanAddr() {
		switch out.Kind() {
		case reflect.Interface, reflect.Ptr, reflect.Map, reflect.Slice:
			out.Set(reflect.Zero(out.Type()))
			return true
		}
	}
	return false
}

func (d *decoder) scalar(n *Node, out reflect.Value) bool {
	var tag string
	var resolved any
	if n.indicatedString() {
		tag, resolved = strTag, n.Value
	} else {
		tag, resolved = resolve("", n.Value)
	}
	if resolved == nil {
		return d.null(out)
	}
	rv := reflect.ValueOf(resolved)
	if out.Type() == rv.Type() {
		out.Set(rv)
		return true
	}
	if out.CanAddr() {
		if u, ok := out.Addr().Interface().(encoding.TextUnmarshaler); ok {
			if err := u.UnmarshalText([]byte(n.Value)); err != nil {
				panic(decodeError{err})
			}
			return true
		}
	}
	switch out.Kind() {
	case reflect.String:
		out.SetString(n.Value)
		return true
	case reflect.Interface:
		if rv.Type().AssignableTo(out.Type()) {
			out.Set(rv)
			return true
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		isDuration := out.Type() == durationType
		switch r := resolved.(type) {
		case int:
			if !isDuration && !out.OverflowInt(int64(r)) {
				out.SetInt(int64(r))
				return true
			}
		case int64:
			if !isDuration && !out.OverflowInt(r) {
				out.SetInt(r)
				return true
			}
		case uint64:
			if !isDuration && r <= math.MaxInt64 && !out.OverflowInt(int64(r)) {
				out.SetInt(int64(r))
				return true
			}
		case float64:
			if !isDuration && r <= math.MaxInt64 && !out.OverflowInt(int64(r)) {
				out.SetInt(int64(r))
				return true
			}
		case string:
			if isDuration {
				if dur, err := time.ParseDuration(r); err == nil {
					out.SetInt(int64(dur))
					return true
				}
			}
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		switch r := resolved.(type) {
		case int:
			if r >= 0 && !out.OverflowUint(uint64(r)) {
				out.SetUint(uint64(r))
				return true
			}
		case int64:
			if r >= 0 && !out.OverflowUint(uint64(r)) {
				out.SetUint(uint64(r))
				return true
			}
		case uint64:
			if !out.OverflowUint(r) {
				out.SetUint(r)
				return true
			}
		case float64:
			if r <= math.MaxUint64 && !out.OverflowUint(uint64(r)) {
				out.SetUint(uint64(r))
				return true
			}
		}
	case reflect.Bool:
		switch r := resolved.(type) {
		case bool:
			out.SetBool(r)
			return true
		case string:
			// YAML 1.1 booleans, accepted only for typed bool targets.
			switch r {
			case "y", "Y", "yes", "Yes", "YES", "on", "On", "ON":
				out.SetBool(true)
				return true
			case "n", "N", "no", "No", "NO", "off", "Off", "OFF":
				out.SetBool(false)
				return true
			}
		}
	case reflect.Float32, reflect.Float64:
		switch r := resolved.(type) {
		case int:
			out.SetFloat(float64(r))
			return true
		case int64:
			out.SetFloat(float64(r))
			return true
		case uint64:
			out.SetFloat(float64(r))
			return true
		case float64:
			out.SetFloat(r)
			return true
		}
	}
	d.terror(n, tag, out)
	return false
}

func (d *decoder) sequence(n *Node, out reflect.Value) bool {
	l := len(n.Content)
	var iface reflect.Value
	switch out.Kind() {
	case reflect.Slice:
		out.Set(reflect.MakeSlice(out.Type(), l, l))
	case reflect.Array:
		if l != out.Len() {
			failf("invalid array: want %d elements but got %d", out.Len(), l)
		}
	case reflect.Interface:
		iface = out
		out = reflect.New(reflect.TypeFor[[]any]()).Elem()
		out.Set(reflect.ValueOf(make([]any, l)))
	default:
		d.terror(n, seqTag, out)
		return false
	}
	et := out.Type().Elem()
	j := 0
	for i := 0; i < l; i++ {
		e := reflect.New(et).Elem()
		if d.unmarshal(n.Content[i], e) {
			out.Index(j).Set(e)
			j++
		}
	}
	if out.Kind() != reflect.Array {
		out.Set(out.Slice(0, j))
	}
	if iface.IsValid() {
		iface.Set(out)
	}
	return true
}

func isMerge(n *Node) bool {
	return n.Kind == ScalarNode && n.Value == "<<" && (n.Tag == "" || n.Tag == "!" || n.Tag == mergeTag)
}

func (d *decoder) mapping(n *Node, out reflect.Value) bool {
	l := len(n.Content)
	nerrs := len(d.terrors)
	for i := 0; i < l; i += 2 {
		ni := n.Content[i]
		if isMerge(ni) {
			failf("line %d: merge keys (<<) are not supported by pkg.krewire.com/go/core/yaml", ni.Line)
		}
		for j := i + 2; j < l; j += 2 {
			if nj := n.Content[j]; ni.Kind == nj.Kind && ni.Value == nj.Value {
				d.terrors = append(d.terrors, fmt.Sprintf("line %d: mapping key %#v already defined at line %d", nj.Line, nj.Value, ni.Line))
			}
		}
	}
	if len(d.terrors) > nerrs {
		return false
	}
	switch out.Kind() {
	case reflect.Struct:
		return d.mappingStruct(n, out)
	case reflect.Map:
	case reflect.Interface:
		iface := out
		if isStringMap(n) {
			out = reflect.MakeMap(d.stringMapType)
		} else {
			out = reflect.MakeMap(d.generalMapType)
		}
		iface.Set(out)
	default:
		d.terror(n, mapTag, out)
		return false
	}

	outt := out.Type()
	kt, et := outt.Key(), outt.Elem()
	savedString, savedGeneral := d.stringMapType, d.generalMapType
	if et == ifaceType {
		if kt.Kind() == reflect.String {
			d.stringMapType = outt
		} else if kt == ifaceType {
			d.generalMapType = outt
		}
	}
	mapIsNew := false
	if out.IsNil() {
		out.Set(reflect.MakeMap(outt))
		mapIsNew = true
	}
	for i := 0; i < l; i += 2 {
		k := reflect.New(kt).Elem()
		if !d.unmarshal(n.Content[i], k) {
			continue
		}
		kkind := k.Kind()
		if kkind == reflect.Interface {
			kkind = k.Elem().Kind()
		}
		if kkind == reflect.Map || kkind == reflect.Slice {
			failf("invalid map key: %#v", k.Interface())
		}
		e := reflect.New(et).Elem()
		if d.unmarshal(n.Content[i+1], e) || n.Content[i+1].ShortTag() == nullTag && (mapIsNew || !out.MapIndex(k).IsValid()) {
			out.SetMapIndex(k, e)
		}
	}
	d.stringMapType, d.generalMapType = savedString, savedGeneral
	return true
}

func isStringMap(n *Node) bool {
	for i := 0; i < len(n.Content); i += 2 {
		if tag := n.Content[i].ShortTag(); tag != strTag && tag != mergeTag {
			return false
		}
	}
	return true
}

func (d *decoder) mappingStruct(n *Node, out reflect.Value) bool {
	sinfo, err := getStructInfo(out.Type())
	if err != nil {
		panic(decodeError{err})
	}
	var inlineMap reflect.Value
	var elemType reflect.Type
	if sinfo.InlineMap != -1 {
		inlineMap = out.Field(sinfo.InlineMap)
		elemType = inlineMap.Type().Elem()
	}
	for _, index := range sinfo.InlineUnmarshalers {
		d.prepare(n, d.fieldByIndex(n, out, index))
	}
	done := make([]bool, len(sinfo.FieldsList))
	name := reflect.New(reflect.TypeOf("")).Elem()
	for i := 0; i < len(n.Content); i += 2 {
		ni := n.Content[i]
		if !d.unmarshal(ni, name) {
			continue
		}
		sname := name.String()
		if info, ok := sinfo.FieldsMap[sname]; ok {
			if done[info.Id] {
				d.terrors = append(d.terrors, fmt.Sprintf("line %d: field %s already set in type %s", ni.Line, sname, out.Type()))
				continue
			}
			done[info.Id] = true
			var field reflect.Value
			if info.Inline == nil {
				field = out.Field(info.Num)
			} else {
				field = d.fieldByIndex(n, out, info.Inline)
			}
			if field.CanSet() {
				d.unmarshal(n.Content[i+1], field)
			}
		} else if sinfo.InlineMap != -1 {
			if inlineMap.IsNil() {
				inlineMap.Set(reflect.MakeMap(inlineMap.Type()))
			}
			value := reflect.New(elemType).Elem()
			d.unmarshal(n.Content[i+1], value)
			inlineMap.SetMapIndex(name, value)
		} else if d.knownFields {
			d.terrors = append(d.terrors, fmt.Sprintf("line %d: field %s not found in type %s", ni.Line, sname, out.Type()))
		}
	}
	return true
}

func (d *decoder) fieldByIndex(n *Node, v reflect.Value, index []int) reflect.Value {
	if n.ShortTag() == nullTag {
		return reflect.Value{}
	}
	for _, num := range index {
		for v.Kind() == reflect.Ptr {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(num)
	}
	return v
}

// ---- struct field information -------------------------------------------

type structInfo struct {
	FieldsMap          map[string]fieldInfo
	FieldsList         []fieldInfo
	InlineMap          int // index of the ,inline map field, or -1
	InlineUnmarshalers [][]int
}

type fieldInfo struct {
	Key       string
	Num       int
	OmitEmpty bool
	Flow      bool
	Id        int   // position in FieldsList
	Inline    []int // index path for fields of inlined structs
}

var structInfoCache sync.Map // reflect.Type -> *structInfo

// getStructInfo describes how a struct maps to YAML keys, following
// gopkg.in/yaml.v3: a `yaml:"key,flags"` tag, else a bare tag without ":",
// else the lower-cased field name; "-" skips the field; flags are
// omitempty, flow and inline. Embedded structs are not inlined unless
// tagged ,inline.
func getStructInfo(st reflect.Type) (*structInfo, error) {
	if v, ok := structInfoCache.Load(st); ok {
		return v.(*structInfo), nil
	}
	n := st.NumField()
	fieldsMap := map[string]fieldInfo{}
	var fieldsList []fieldInfo
	inlineMap := -1
	var inlineUnmarshalers [][]int
	for i := 0; i < n; i++ {
		field := st.Field(i)
		if field.PkgPath != "" && !field.Anonymous {
			continue
		}
		info := fieldInfo{Num: i}
		tag := field.Tag.Get("yaml")
		if tag == "" && !strings.Contains(string(field.Tag), ":") {
			tag = string(field.Tag)
		}
		if tag == "-" {
			continue
		}
		inline := false
		if parts := strings.Split(tag, ","); len(parts) > 1 {
			for _, flag := range parts[1:] {
				switch flag {
				case "omitempty":
					info.OmitEmpty = true
				case "flow":
					info.Flow = true
				case "inline":
					inline = true
				default:
					return nil, fmt.Errorf("yaml: unsupported flag %q in tag %q of type %s", flag, tag, st)
				}
			}
			tag = parts[0]
		}
		if inline {
			switch field.Type.Kind() {
			case reflect.Map:
				if inlineMap >= 0 {
					return nil, errors.New("yaml: multiple ,inline maps in struct " + st.String())
				}
				if field.Type.Key() != reflect.TypeOf("") {
					return nil, errors.New("yaml: option ,inline needs a map with string keys in struct " + st.String())
				}
				inlineMap = info.Num
			case reflect.Struct, reflect.Ptr:
				ftype := field.Type
				for ftype.Kind() == reflect.Ptr {
					ftype = ftype.Elem()
				}
				if ftype.Kind() != reflect.Struct {
					return nil, errors.New("yaml: option ,inline may only be used on a struct or map field")
				}
				if reflect.PointerTo(ftype).Implements(unmarshalerType) {
					inlineUnmarshalers = append(inlineUnmarshalers, []int{i})
					continue
				}
				sinfo, err := getStructInfo(ftype)
				if err != nil {
					return nil, err
				}
				for _, index := range sinfo.InlineUnmarshalers {
					inlineUnmarshalers = append(inlineUnmarshalers, append([]int{i}, index...))
				}
				for _, finfo := range sinfo.FieldsList {
					if _, found := fieldsMap[finfo.Key]; found {
						return nil, errors.New("yaml: duplicated key '" + finfo.Key + "' in struct " + st.String())
					}
					if finfo.Inline == nil {
						finfo.Inline = []int{i, finfo.Num}
					} else {
						finfo.Inline = append([]int{i}, finfo.Inline...)
					}
					finfo.Id = len(fieldsList)
					fieldsMap[finfo.Key] = finfo
					fieldsList = append(fieldsList, finfo)
				}
			default:
				return nil, errors.New("yaml: option ,inline may only be used on a struct or map field")
			}
			continue
		}
		if tag != "" {
			info.Key = tag
		} else {
			info.Key = strings.ToLower(field.Name)
		}
		if _, found := fieldsMap[info.Key]; found {
			return nil, errors.New("yaml: duplicated key '" + info.Key + "' in struct " + st.String())
		}
		info.Id = len(fieldsList)
		fieldsList = append(fieldsList, info)
		fieldsMap[info.Key] = info
	}
	sinfo := &structInfo{FieldsMap: fieldsMap, FieldsList: fieldsList, InlineMap: inlineMap, InlineUnmarshalers: inlineUnmarshalers}
	structInfoCache.Store(st, sinfo)
	return sinfo, nil
}
