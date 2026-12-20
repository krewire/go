package web

import (
	"net/http"
	"strconv"

	"pkg.krewire.com/go/security/crypto"
)

// CookieBuilder fluently constructs and writes a cookie.
type CookieBuilder struct {
	c http.Cookie
}

// Cookie starts a builder for name=value.
func Cookie(name, value string) *CookieBuilder {
	return &CookieBuilder{c: http.Cookie{Name: name, Value: value, Path: "/"}}
}

// Path restricts the cookie to a URL path prefix.
func (b *CookieBuilder) Path(p string) *CookieBuilder { b.c.Path = p; return b }

// Domain scopes the cookie to a domain.
func (b *CookieBuilder) Domain(d string) *CookieBuilder { b.c.Domain = d; return b }

// MaxAge sets lifetime in seconds (negative deletes).
func (b *CookieBuilder) MaxAge(seconds int) *CookieBuilder { b.c.MaxAge = seconds; return b }

// Secure sends the cookie over HTTPS only.
func (b *CookieBuilder) Secure() *CookieBuilder { b.c.Secure = true; return b }

// HTTPOnly hides the cookie from JavaScript.
func (b *CookieBuilder) HTTPOnly() *CookieBuilder { b.c.HttpOnly = true; return b }

// SameSite sets the cross-site policy (Lax default in browsers).
func (b *CookieBuilder) SameSite(s http.SameSite) *CookieBuilder { b.c.SameSite = s; return b }

// Write attaches the cookie to the response.
func (b *CookieBuilder) Write(w http.ResponseWriter) {
	http.SetCookie(w, &b.c)
}

// DeleteCookie clears a cookie on the client.
func DeleteCookie(w http.ResponseWriter, name, path string) {
	if path == "" {
		path = "/"
	}
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		HttpOnly: true,
	})
}

// CookieVal returns the named request cookie's value, "" when absent.
func (r *Request) CookieVal(name string) string {
	return cookieVal(r.Request, name)
}

func cookieVal(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

// SignedCookie creates an HTTPOnly cookie whose value is HMAC-signed with signer.
func SignedCookie(name, value string, signer *crypt.Signer) *CookieBuilder {
	return Cookie(name, signer.Sign([]byte(value))).HTTPOnly()
}

// ReadSignedCookie reads and verifies a signed cookie from the request.
func (r *Request) ReadSignedCookie(name string, signer *crypt.Signer) (string, error) {
	raw := r.CookieVal(name)
	if raw == "" {
		return "", http.ErrNoCookie
	}
	b, err := signer.Verify(raw)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// EncryptedCookie creates an HTTPOnly cookie whose value is AES-GCM encrypted with enc.
func EncryptedCookie(name, value string, enc *crypt.Encrypter) (*CookieBuilder, error) {
	tok, err := enc.EncryptString(value)
	if err != nil {
		return nil, err
	}
	return Cookie(name, tok).HTTPOnly(), nil
}

// ReadEncryptedCookie reads and decrypts an encrypted cookie from the request.
func (r *Request) ReadEncryptedCookie(name string, enc *crypt.Encrypter) (string, error) {
	raw := r.CookieVal(name)
	if raw == "" {
		return "", http.ErrNoCookie
	}
	return enc.DecryptString(raw)
}

func strconvItoa(n int) string { return strconv.Itoa(n) }
