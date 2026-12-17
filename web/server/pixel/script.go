package pixel

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"html"
	"html/template"
	"regexp"
	"slices"
	"strings"
)

// NewNonce returns a fresh 128-bit CSP nonce for one response.
func NewNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails (crypto/rand, Go 1.24+)
	return base64.StdEncoding.EncodeToString(b)
}

var nonceRe = regexp.MustCompile(`^[A-Za-z0-9+/_-]{16,}={0,2}$`)

// ValidNonce reports whether n is usable in a CSP header and attribute.
func ValidNonce(n string) bool { return nonceRe.MatchString(n) }

// metaBaseCode is the Meta Pixel base code loader (DocMetaBaseCode); the
// script URL is passed in as v.
const metaBaseCode = `!function(f,b,e,v,n,t,s){if(f.fbq)return;n=f.fbq=function(){n.callMethod?n.callMethod.apply(n,arguments):n.queue.push(arguments)};if(!f._fbq)f._fbq=n;n.push=n;n.loaded=!0;n.version='2.0';n.queue=[];t=b.createElement(e);t.async=!0;t.src=v;s=b.getElementsByTagName(e)[0];s.parentNode.insertBefore(t,s)}(window,document,'script',%s);`

// tiktokBaseCode is the TikTok Pixel base code queue stub and loader; the
// script URL is passed in. VerifyProviderDoc: TikTok publishes it only in
// Events Manager.
const tiktokBaseCode = `!function(w,d,t){w.TiktokAnalyticsObject=t;var ttq=w[t]=w[t]||[];ttq.methods=["page","track","identify","instances","debug","on","off","once","ready","alias","group","enableCookie","disableCookie","holdConsent","revokeConsent","grantConsent"],ttq.setAndDefer=function(t,e){t[e]=function(){t.push([e].concat(Array.prototype.slice.call(arguments,0)))}};for(var i=0;i<ttq.methods.length;i++)ttq.setAndDefer(ttq,ttq.methods[i]);ttq.instance=function(t){for(var e=ttq._i[t]||[],n=0;n<ttq.methods.length;n++)ttq.setAndDefer(e,ttq.methods[n]);return e},ttq.load=function(e,n){var r=%s;ttq._i=ttq._i||{},ttq._i[e]=[],ttq._i[e]._u=r,ttq._t=ttq._t||{},ttq._t[e]=+new Date,ttq._o=ttq._o||{},ttq._o[e]=n||{};n=d.createElement("script");n.type="text/javascript",n.async=!0,n.src=r+"?sdkid="+e+"&lib="+t;e=d.getElementsByTagName("script")[0];e.parentNode.insertBefore(n,e)}}(window,document,"ttq");`

// elementListener fires element events from data attributes rendered by
// the krewire/ui landing components (data-kiw-event, data-kiw-px-*). M maps
// neutral events to platform event names.
const elementListener = `function fire(el){var m=M[el.getAttribute("data-kiw-event")],id;if(!m)return;` +
	`if(m.meta&&w.fbq&&(id=el.getAttribute("data-kiw-px-meta")))w.fbq("trackSingle",id,m.meta);` +
	`if(m.tiktok&&w.ttq&&(id=el.getAttribute("data-kiw-px-tiktok")))w.ttq.instance(id).track(m.tiktok);` +
	`if(w.gtag&&(id=el.getAttribute("data-kiw-px-google-ads"))&&id.indexOf("/")>0)w.gtag("event","conversion",{send_to:id});}` +
	`d.addEventListener("click",function(e){var el=e.target.closest&&e.target.closest("a[data-kiw-event],button[data-kiw-event]");if(el)fire(el)},true);` +
	`d.addEventListener("submit",function(e){var f=e.target;if(f.getAttribute&&f.getAttribute("data-kiw-event"))fire(f)},true);`

// js marshals v as a JavaScript literal. encoding/json escapes <, > and &,
// so the result cannot close the script element.
func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

// Script returns the pixel bootstrap for the plan: loaders, init calls,
// load events and the element listener, every element carrying nonce. It
// is empty when nothing may load, so no third-party script is emitted
// without an ID and the required consent.
func (p Plan) Script(nonce string) template.HTML {
	if !p.Load || (nonce != "" && !ValidNonce(nonce)) {
		return ""
	}
	attr := ""
	if nonce != "" {
		attr = ` nonce="` + html.EscapeString(nonce) + `"`
	}
	ids := map[Platform][]string{}
	for _, c := range p.Pixels {
		id := c.ID
		if c.Platform == GoogleAds {
			id, _, _ = strings.Cut(id, "/")
		}
		if !slices.Contains(ids[c.Platform], id) {
			ids[c.Platform] = append(ids[c.Platform], id)
		}
	}
	var out, s strings.Builder
	if g := ids[GoogleAds]; len(g) > 0 {
		out.WriteString(`<script async` + attr + ` src="` + html.EscapeString(GoogleTagURL+g[0]) + `"></script>` + "\n")
	}
	s.WriteString("(function(w,d){")
	if len(ids[Meta]) > 0 {
		s.WriteString(strings.Replace(metaBaseCode, "%s", js(MetaLoaderURL), 1))
		for _, id := range ids[Meta] {
			s.WriteString("w.fbq(\"init\"," + js(id) + ");")
		}
	}
	if len(ids[TikTok]) > 0 {
		s.WriteString(strings.Replace(tiktokBaseCode, "%s", js(TikTokLoaderURL), 1))
		for _, id := range ids[TikTok] {
			s.WriteString("w.ttq.load(" + js(id) + ");")
		}
	}
	if len(ids[GoogleAds]) > 0 {
		analytics := "denied"
		if p.Mode.Allows(p.Consent, Analytics) {
			analytics = "granted"
		}
		s.WriteString(`w.dataLayer=w.dataLayer||[];function gtag(){w.dataLayer.push(arguments);}w.gtag=gtag;`)
		s.WriteString(`gtag("consent","default",{ad_storage:"granted",ad_user_data:"granted",ad_personalization:"granted",analytics_storage:` + js(analytics) + `});gtag("js",new Date());`)
		for _, id := range ids[GoogleAds] {
			s.WriteString("gtag(\"config\"," + js(id) + ");")
		}
	}
	var purchase []string
	for _, f := range p.Fires {
		if !f.Fires || f.Trigger != "load" {
			continue
		}
		switch {
		case f.Event == PageView && f.Platform == Meta:
			s.WriteString("w.fbq(\"trackSingle\"," + js(f.PixelID) + ",\"PageView\");")
		case f.Event == PageView && f.Platform == TikTok:
			s.WriteString("w.ttq.instance(" + js(f.PixelID) + ").page();")
		case f.Event == Purchase && p.order != nil:
			o := p.order
			params := js(map[string]any{"value": o.Value, "currency": o.Currency})
			switch f.Platform {
			case Meta:
				purchase = append(purchase, "w.fbq(\"trackSingle\","+js(f.PixelID)+","+js(f.PlatformEvent)+","+params+",{eventID:k});")
			case TikTok:
				purchase = append(purchase, "w.ttq.instance("+js(f.PixelID)+").track("+js(f.PlatformEvent)+","+params+",{event_id:k});")
			case GoogleAds:
				purchase = append(purchase, "w.gtag(\"event\",\"conversion\","+js(map[string]any{"send_to": f.PixelID, "value": o.Value, "currency": o.Currency, "transaction_id": o.ID})+");")
			}
		}
	}
	if len(purchase) > 0 {
		// Once per order even when the success page is reloaded: the server
		// dedupes by order, and the browser remembers the key.
		s.WriteString("(function(k){try{var s=w.localStorage;if(s.getItem(\"kiw:px:\"+k))return;s.setItem(\"kiw:px:\"+k,\"1\")}catch(e){}")
		s.WriteString(strings.Join(purchase, ""))
		s.WriteString("})(" + js(p.order.DedupeKey()) + ");")
	}
	if len(p.events) > 0 {
		m := map[Event]map[string]string{}
		for _, ev := range p.events {
			names := map[string]string{}
			for pl, key := range map[Platform]string{Meta: "meta", TikTok: "tiktok"} {
				if mp, ok := EventNames[ev][pl]; ok {
					names[key] = mp.Name
				}
			}
			m[ev] = names
		}
		s.WriteString("var M=" + js(m) + ";" + elementListener)
	}
	s.WriteString("})(window,document);")
	out.WriteString("<script" + attr + ">" + s.String() + "</script>\n")
	return template.HTML(out.String()) // values are JSON-encoded; IDs are validated
}

// CSP returns the Content-Security-Policy for a response: base plus the
// nonce on script-src and style-src, plus the sources of the given
// platforms. With no platforms, script-src gains only the nonce, so pages
// without pixels never allow third-party scripts. Directives missing from
// base start from default-src.
func CSP(base, nonce string, platforms []Platform) string {
	if strings.TrimSpace(base) == "" {
		base = "default-src 'self'"
	}
	var order []string
	dirs := map[string][]string{}
	for _, part := range strings.Split(base, ";") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		name := strings.ToLower(f[0])
		if _, dup := dirs[name]; !dup {
			order = append(order, name)
			dirs[name] = f[1:]
		}
	}
	extend := func(name string, srcs ...string) {
		if _, ok := dirs[name]; !ok {
			order = append(order, name)
			dirs[name] = slices.Clone(dirs["default-src"])
			if len(dirs[name]) == 0 {
				dirs[name] = []string{"'self'"}
			}
		}
		for _, s := range srcs {
			if !slices.Contains(dirs[name], s) {
				dirs[name] = append(dirs[name], s)
			}
		}
	}
	if ValidNonce(nonce) {
		extend("script-src", "'nonce-"+nonce+"'")
		extend("style-src", "'nonce-"+nonce+"'")
	}
	for _, p := range platforms {
		if spec, ok := Specs[p]; ok {
			for _, d := range []string{"script-src", "img-src", "connect-src", "frame-src"} {
				if srcs := spec.CSP[d]; len(srcs) > 0 {
					extend(d, srcs...)
				}
			}
		}
	}
	parts := make([]string, 0, len(order))
	for _, n := range order {
		parts = append(parts, strings.TrimSpace(n+" "+strings.Join(dirs[n], " ")))
	}
	return strings.Join(parts, "; ")
}
