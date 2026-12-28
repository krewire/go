package html

import (
	stdhtml "html"
	"strings"
	"unicode/utf8"
)

const escapedChars = "&'<>\"\r"

var escaper = strings.NewReplacer(
	"&", "&amp;", "'", "&#39;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "\r", "&#13;",
)

// EscapeString escapes <, >, &, ', " and carriage return so s can be placed
// in HTML text or a quoted attribute value.
func EscapeString(s string) string {
	if !strings.ContainsAny(s, escapedChars) {
		return s
	}
	return escaper.Replace(s)
}

// UnescapeString decodes character references such as "&lt;", "&#233;"
// and "&eacute;". It is the standard library's html.UnescapeString, except
// that a numeric reference without digits ("&#;", "&#x;") stays literal, as
// the HTML standard requires.
func UnescapeString(s string) string {
	if !strings.Contains(s, "&#") {
		return stdhtml.UnescapeString(s)
	}
	var b strings.Builder
	last := 0
	for i := strings.Index(s, "&#"); i >= 0; {
		if !hasNumericDigits(s[i:]) {
			b.WriteString(stdhtml.UnescapeString(s[last:i]))
			b.WriteByte('&')
			last = i + 1
		}
		next := strings.Index(s[i+1:], "&#")
		if next < 0 {
			break
		}
		i += 1 + next
	}
	b.WriteString(stdhtml.UnescapeString(s[last:]))
	return b.String()
}

// hasNumericDigits reports whether ref, which starts with "&#", continues
// with at least one digit of its base.
func hasNumericDigits(ref string) bool {
	if len(ref) > 2 && (ref[2] == 'x' || ref[2] == 'X') {
		if len(ref) < 4 {
			return false
		}
		c := ref[3]
		return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
	}
	return len(ref) > 2 && ref[2] >= '0' && ref[2] <= '9'
}

// escapeComment escapes "&" and any ">" that would end the comment early.
func escapeComment(s string) string {
	if !strings.ContainsAny(s, "&>") {
		return s
	}
	var b strings.Builder
	for j := 0; j < len(s); j++ {
		switch c := s[j]; {
		case c == '&':
			b.WriteString("&amp;")
		case c == '>' && (j == 0 || s[j-1] == '!' || s[j-1] == '-'):
			b.WriteString("&gt;")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// convertNewlines turns "\r\n" and lone "\r" into "\n".
func convertNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// unescapeAttr decodes character references in an attribute value. As the
// standard requires, a named reference without a terminating ";" that is
// followed by an alphanumeric character or "=" is left alone, so query
// strings such as "?a=1&copy=2" survive.
func unescapeAttr(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '&' {
			b.WriteByte(s[i])
			i++
			continue
		}
		j := i + 1
		if j < len(s) && s[j] == '#' {
			// Numeric references are always decoded.
			k := j + 1
			for k < len(s) && (isAlnum(s[k])) {
				k++
			}
			if k < len(s) && s[k] == ';' {
				k++
			}
			b.WriteString(UnescapeString(s[i:k]))
			i = k
			continue
		}
		k := j
		for k < len(s) && isAlnum(s[k]) {
			k++
		}
		if k < len(s) && s[k] == ';' {
			// A complete "&name;" decodes to a value without ";". Anything
			// else matched at most a legacy prefix, handled below.
			if r := stdhtml.UnescapeString(s[i : k+1]); !strings.HasSuffix(r, ";") {
				b.WriteString(r)
				i = k + 1
				continue
			}
		}
		// No ";": find the longest legacy reference that is a prefix of
		// the name, as UnescapeString does, and keep it literal when more
		// name characters or "=" follow it.
		decoded := false
		for e := k; e > j; e-- {
			r := stdhtml.UnescapeString(s[i:e])
			if r == s[i:e] || strings.HasSuffix(r, s[e-1:e]) {
				continue // not a reference, or only a shorter prefix matched
			}
			if e < len(s) && (isAlnum(s[e]) || s[e] == '=') {
				break
			}
			b.WriteString(r)
			i, decoded = e, true
			break
		}
		if !decoded {
			b.WriteByte('&')
			i++
		}
	}
	return b.String()
}

// replaceNUL replaces NUL bytes with U+FFFD.
func replaceNUL(s string) string {
	if !strings.Contains(s, "\x00") {
		return s
	}
	return strings.ReplaceAll(s, "\x00", string(utf8.RuneError))
}
