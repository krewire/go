package marketing

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
)

// One-click unsubscribe header names and value (RFC 2369, RFC 8058).
const (
	HeaderListUnsubscribe     = "List-Unsubscribe"
	HeaderListUnsubscribePost = "List-Unsubscribe-Post"
	ListUnsubscribeOneClick   = "List-Unsubscribe=One-Click"
)

// UnsubscribeURL appends the token to an HTTPS endpoint. RFC 8058 requires
// HTTPS for one-click unsubscribe, so other schemes are refused.
func UnsubscribeURL(endpoint, token string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return "", ErrInvalidInput
	}
	q := u.Query()
	q.Set("token", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ListUnsubscribeHeaders returns the headers every campaign message carries.
// mailto is optional (an address such as unsubscribe@example.com).
func ListUnsubscribeHeaders(endpoint, token, mailto string) (map[string]string, error) {
	link, err := UnsubscribeURL(endpoint, token)
	if err != nil {
		return nil, err
	}
	v := "<" + link + ">"
	if mailto != "" {
		addr, err := NormalizeEmail(mailto)
		if err != nil {
			return nil, err
		}
		v = "<mailto:" + addr + "?subject=unsubscribe>, " + v
	}
	if strings.ContainsAny(v, "\r\n") {
		return nil, ErrInvalidInput
	}
	return map[string]string{HeaderListUnsubscribe: v, HeaderListUnsubscribePost: ListUnsubscribeOneClick}, nil
}

var unsubscribePage = template.Must(template.New("u").Parse(`<!doctype html><meta charset="utf-8"><title>Unsubscribe</title>` +
	`{{if .Done}}<p>You have been unsubscribed.</p>{{else}}<form method="post"><input type="hidden" name="token" value="{{.Token}}">` +
	`<button type="submit">Unsubscribe</button></form>{{end}}`))

// UnsubscribeHandler serves the one-click endpoint without login. POST (the
// RFC 8058 one-click request from a mail client, or the page's form)
// unsubscribes; GET only renders a confirmation form, so link scanners that
// prefetch URLs never unsubscribe anyone. Any invalid or tampered token gets
// the same 400 answer.
func UnsubscribeHandler(s *Subscriptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		token := r.URL.Query().Get("token")
		switch r.Method {
		case http.MethodGet:
			if _, err := s.Signer.Verify(token, PurposeUnsubscribe, s.now()); err != nil {
				http.Error(w, "invalid unsubscribe link", http.StatusBadRequest)
				return
			}
			_ = unsubscribePage.Execute(w, map[string]any{"Token": token})
		case http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			if t := r.PostForm.Get("token"); t != "" {
				token = t
			}
			err := s.Unsubscribe(r.Context(), token)
			switch {
			case errors.Is(err, ErrInvalidToken), errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalidEmail):
				http.Error(w, "invalid unsubscribe link", http.StatusBadRequest)
			case err != nil:
				http.Error(w, "unsubscribe failed", http.StatusInternalServerError)
			default:
				_ = unsubscribePage.Execute(w, map[string]any{"Done": true})
			}
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
