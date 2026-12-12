package pixel

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/krewire/krewire/web"
)

// Category is a consent category.
type Category string

// Consent categories. Pixels are marketing.
const (
	Necessary Category = "necessary"
	Analytics Category = "analytics"
	Marketing Category = "marketing"
)

// Mode is the consent policy of a store.
type Mode string

// Consent modes.
const (
	// ModeOptIn (the default, also for "") denies analytics and marketing
	// until the visitor grants them: no pixel script is emitted before.
	ModeOptIn Mode = "opt_in"
	// ModeOptOut grants them until the visitor declines.
	ModeOptOut Mode = "opt_out"
	// ModeOff does not gate pixels; only for markets whose law allows it.
	ModeOff Mode = "off"
)

// Valid reports whether m is a known mode ("" is opt-in).
func (m Mode) Valid() bool { return m == "" || m == ModeOptIn || m == ModeOptOut || m == ModeOff }

// Consent is a visitor's choice. Decided is false until they chose.
type Consent struct {
	Decided   bool `json:"decided"`
	Analytics bool `json:"analytics"`
	Marketing bool `json:"marketing"`
}

// Allows reports whether the category may run under the mode.
func (m Mode) Allows(c Consent, cat Category) bool {
	if cat == Necessary || m == ModeOff {
		return true
	}
	granted := c.Marketing
	if cat == Analytics {
		granted = c.Analytics
	}
	if m == ModeOptOut {
		return !c.Decided || granted
	}
	return c.Decided && granted
}

// CookieName is the consent cookie.
const CookieName = "kiw_consent"

// ConsentMaxAge is how long a choice is kept (180 days).
const ConsentMaxAge = 180 * 24 * 3600

// String encodes the choice as the cookie value, e.g. "v1.a0.m1".
func (c Consent) String() string {
	b := func(v bool) string {
		if v {
			return "1"
		}
		return "0"
	}
	return "v1.a" + b(c.Analytics) + ".m" + b(c.Marketing)
}

// ParseConsent decodes a cookie value; anything else is undecided.
func ParseConsent(v string) Consent {
	parts := strings.Split(v, ".")
	if len(parts) != 3 || parts[0] != "v1" || len(parts[1]) != 2 || len(parts[2]) != 2 ||
		parts[1][0] != 'a' || parts[2][0] != 'm' {
		return Consent{}
	}
	return Consent{Decided: true, Analytics: parts[1][1] == '1', Marketing: parts[2][1] == '1'}
}

// FromRequest reads the visitor's consent cookie.
func FromRequest(r *http.Request) Consent {
	if c, err := r.Cookie(CookieName); err == nil {
		return ParseConsent(c.Value)
	}
	return Consent{}
}

// WriteConsent stores the choice with the web cookie helpers.
func WriteConsent(w http.ResponseWriter, c Consent, secure bool) {
	b := web.Cookie(CookieName, c.String()).MaxAge(ConsentMaxAge).HTTPOnly().SameSite(http.SameSiteLaxMode)
	if secure {
		b = b.Secure()
	}
	b.Write(w)
}

// ConsentHandler records a choice posted by the banner form and redirects
// back. Fields: choice=all|necessary|custom (custom reads the analytics and
// marketing checkboxes) and return (a local path). Cross-site posts are
// refused, so another site cannot grant consent for the visitor.
func ConsentHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if !sameOrigin(r) {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		c := Consent{Decided: true}
		switch r.PostForm.Get("choice") {
		case "all":
			c.Analytics, c.Marketing = true, true
		case "custom":
			c.Analytics = r.PostForm.Get("analytics") != ""
			c.Marketing = r.PostForm.Get("marketing") != ""
		}
		WriteConsent(w, c, r.TLS != nil)
		http.Redirect(w, r, localPath(r.PostForm.Get("return")), http.StatusSeeOther)
	})
}

func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
	default:
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true // non-browser client or old browser without Origin on same-site POST
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n") {
		return "/"
	}
	return p
}

// BannerText is the copy of the consent banner.
type BannerText struct {
	Message, Accept, Decline string
}

// DefaultBannerText is used for empty fields.
var DefaultBannerText = BannerText{
	Message: "We use advertising cookies to measure our ads. Allow marketing cookies?",
	Accept:  "Allow",
	Decline: "Only necessary",
}

// BannerCSS styles the banner; render it inside the page's nonce'd style.
const BannerCSS = `.kiw-consent{position:fixed;inset:auto 1rem 1rem 1rem;z-index:50;display:flex;flex-wrap:wrap;gap:.75rem;align-items:center;justify-content:space-between;padding:1rem;border-radius:var(--radius,10px);background:var(--bg,#fff);color:inherit;box-shadow:0 4px 24px rgba(0,0,0,.18)}.kiw-consent p{margin:0}.kiw-consent form{display:flex;gap:.5rem}`

var bannerTemplate = template.Must(template.New("consent").Parse(`<aside class="kiw-consent" role="dialog" aria-label="Cookie consent"><p>{{.T.Message}}</p><form method="post" action="{{.Action}}"><input type="hidden" name="return" value="{{.Return}}"><button type="submit" name="choice" value="necessary" class="kiw-sbtn kiw-sbtn-secondary">{{.T.Decline}}</button><button type="submit" name="choice" value="all" class="kiw-sbtn kiw-sbtn-primary">{{.T.Accept}}</button></form></aside>`))

// Banner renders a script-free consent banner that posts to action
// (served by ConsentHandler) and returns to returnTo.
func Banner(action, returnTo string, t BannerText) template.HTML {
	if t.Message == "" {
		t.Message = DefaultBannerText.Message
	}
	if t.Accept == "" {
		t.Accept = DefaultBannerText.Accept
	}
	if t.Decline == "" {
		t.Decline = DefaultBannerText.Decline
	}
	var b strings.Builder
	_ = bannerTemplate.Execute(&b, map[string]any{"T": t, "Action": action, "Return": localPath(returnTo)})
	return template.HTML(b.String()) // escaped by html/template
}
