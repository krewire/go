package yaml

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// resolveTable classifies the first byte of a plain scalar: 'S' sign,
// 'D' digit, 'M' a word or symbol that may be in resolveMap, '.' a
// possible float. Zero means the scalar is always a string.
var resolveTable = func() (t [256]byte) {
	t['+'], t['-'] = 'S', 'S'
	for c := '0'; c <= '9'; c++ {
		t[c] = 'D'
	}
	for _, c := range "yYnNtTfFoO~" {
		t[c] = 'M'
	}
	t['.'] = '.'
	return t
}()

type resolved struct {
	tag   string
	value any
}

// resolveMap holds the plain scalars with a fixed meaning: the YAML 1.2
// core schema booleans, nulls and special floats, plus the merge key.
var resolveMap = func() map[string]resolved {
	m := map[string]resolved{}
	add := func(tag string, v any, words ...string) {
		for _, w := range words {
			m[w] = resolved{tag, v}
		}
	}
	add(boolTag, true, "true", "True", "TRUE")
	add(boolTag, false, "false", "False", "FALSE")
	add(nullTag, nil, "", "~", "null", "Null", "NULL")
	add(floatTag, math.NaN(), ".nan", ".NaN", ".NAN")
	add(floatTag, math.Inf(+1), ".inf", ".Inf", ".INF", "+.inf", "+.Inf", "+.INF")
	add(floatTag, math.Inf(-1), "-.inf", "-.Inf", "-.INF")
	add(mergeTag, "<<", "<<")
	return m
}()

var yamlStyleFloat = regexp.MustCompile(`^[-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?$`)

// resolve returns the tag and Go value of an untagged plain scalar, using
// the YAML 1.2 core schema as gopkg.in/yaml.v3 applies it: integers in
// decimal, 0x, 0o, 0b and legacy 0777 octal form (with "_" separators),
// floats, booleans, nulls and timestamps. Integers are int when they fit,
// else int64 or uint64. Anything else is a string.
func resolve(tag, in string) (string, any) {
	if tag != "" {
		return tag, in
	}
	hint := byte('N')
	if in != "" {
		hint = resolveTable[in[0]]
	}
	if hint == 0 {
		return strTag, in
	}
	if r, ok := resolveMap[in]; ok {
		return r.tag, r.value
	}
	switch hint {
	case '.':
		if f, err := strconv.ParseFloat(in, 64); err == nil {
			return floatTag, f
		}
	case 'D', 'S':
		if t, ok := parseTimestamp(in); ok {
			return tsTag, t
		}
		plain := strings.ReplaceAll(in, "_", "")
		if i, err := strconv.ParseInt(plain, 0, 64); err == nil {
			return intTag, intValue(i)
		}
		if u, err := strconv.ParseUint(plain, 0, 64); err == nil {
			return intTag, u
		}
		if yamlStyleFloat.MatchString(plain) {
			if f, err := strconv.ParseFloat(plain, 64); err == nil {
				return floatTag, f
			}
		}
		switch {
		case strings.HasPrefix(plain, "0b"):
			if i, err := strconv.ParseInt(plain[2:], 2, 64); err == nil {
				return intTag, intValue(i)
			}
			if u, err := strconv.ParseUint(plain[2:], 2, 64); err == nil {
				return intTag, u
			}
		case strings.HasPrefix(plain, "-0b"):
			if i, err := strconv.ParseInt("-"+plain[3:], 2, 64); err == nil {
				return intTag, int(i)
			}
		case strings.HasPrefix(plain, "0o"):
			if i, err := strconv.ParseInt(plain[2:], 8, 64); err == nil {
				return intTag, intValue(i)
			}
			if u, err := strconv.ParseUint(plain[2:], 8, 64); err == nil {
				return intTag, u
			}
		case strings.HasPrefix(plain, "-0o"):
			if i, err := strconv.ParseInt("-"+plain[3:], 8, 64); err == nil {
				return intTag, int(i)
			}
		}
	}
	return strTag, in
}

// intValue returns i as an int when it fits, else as an int64.
func intValue(i int64) any {
	if i == int64(int(i)) {
		return int(i)
	}
	return i
}

var timestampFormats = []string{
	"2006-1-2T15:4:5.999999999Z07:00",
	"2006-1-2t15:4:5.999999999Z07:00",
	"2006-1-2 15:4:5.999999999",
	"2006-1-2",
}

// parseTimestamp parses the timestamp forms gopkg.in/yaml.v3 accepts; all
// start with a four-digit year and "-".
func parseTimestamp(s string) (time.Time, bool) {
	i := 0
	for ; i < len(s); i++ {
		if c := s[i]; c < '0' || c > '9' {
			break
		}
	}
	if i != 4 || i == len(s) || s[i] != '-' {
		return time.Time{}, false
	}
	for _, format := range timestampFormats {
		if t, err := time.Parse(format, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
