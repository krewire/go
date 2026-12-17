package storage

import (
	"errors"
	"net/url"
	"strings"
)

// URLer is implemented by stores that can turn a key into a URL a browser can
// fetch. Applications store keys and build URLs at render time, so changing
// the configured base changes every URL without a data migration.
type URLer interface {
	URL(key string) (string, error)
}

var (
	// ErrInvalidKey is returned for keys that are empty, absolute, contain
	// traversal segments, backslashes or control characters.
	ErrInvalidKey = errors.New("storage: invalid key")
	// ErrNoPublicURL is returned when a store has no public URL configured.
	ErrNoPublicURL = errors.New("storage: no public URL configured")
	// ErrInvalidBaseURL is returned for a public base that is not an
	// absolute http(s) URL or a root-relative path.
	ErrInvalidBaseURL = errors.New("storage: invalid public base URL")
)

// MaxKeyLen bounds key length (the S3 limit).
const MaxKeyLen = 1024

// ValidateKey checks that key is a relative, slash-separated object key with
// no empty, "." or ".." segment, no backslash and no control character.
// Unlike CleanKey it never rewrites a key: a suspicious key is an error.
func ValidateKey(key string) error {
	if key == "" || len(key) > MaxKeyLen || strings.HasPrefix(key, "/") || strings.ContainsRune(key, '\\') {
		return ErrInvalidKey
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return ErrInvalidKey
		}
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ErrInvalidKey
		}
	}
	return nil
}

// PublicURL builds URLs from a configured base: an absolute http(s) URL (a
// CDN or bucket domain) or a root-relative path such as "/media".
type PublicURL struct {
	base string
}

// NewPublicURL validates the base. Query strings, fragments and userinfo are
// refused so a secret can never ride along in a rendered URL.
func NewPublicURL(base string) (PublicURL, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return PublicURL{}, ErrInvalidBaseURL
	}
	u, err := url.Parse(base)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || u.User != nil || strings.HasSuffix(base, "?") {
		return PublicURL{}, ErrInvalidBaseURL
	}
	switch {
	case u.Scheme == "http" || u.Scheme == "https":
		if u.Host == "" {
			return PublicURL{}, ErrInvalidBaseURL
		}
	case u.Scheme == "" && u.Host == "" && strings.HasPrefix(base, "/") && !strings.HasPrefix(base, "//"):
	default:
		return PublicURL{}, ErrInvalidBaseURL
	}
	return PublicURL{base: base}, nil
}

// URL joins the base and the escaped key segments.
func (p PublicURL) URL(key string) (string, error) {
	if p.base == "" {
		return "", ErrNoPublicURL
	}
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	return p.base + "/" + escapeKey(key, false), nil
}

// escapeKey percent-encodes every byte outside the RFC 3986 unreserved set,
// keeping "/" between segments (the AWS SigV4 canonical URI encoding).
func escapeKey(key string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			b.WriteString("%" + strings.ToUpper(hex2(c)))
		}
	}
	return b.String()
}

func hex2(c byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[c>>4], digits[c&0xf]})
}

// URL implements URLer for the local driver from Local.PublicBase.
func (s *Local) URL(key string) (string, error) {
	if s == nil || s.PublicBase == "" {
		return "", ErrNoPublicURL
	}
	p, err := NewPublicURL(s.PublicBase)
	if err != nil {
		return "", err
	}
	return p.URL(key)
}

var _ URLer = (*Local)(nil)
