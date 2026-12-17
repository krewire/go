package pixel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const (
	metaID   = "123456789012345"
	tiktokID = "C4ABCDEFGHIJ12345678"
	gadsID   = "AW-123456789"
	gadsConv = "AW-123456789/AbC-D_efG"
)

func TestResolveFallbackOrder(t *testing.T) {
	store := Set{Meta: "111111111111111", TikTok: tiktokID, GoogleAds: gadsID}
	for _, tc := range []struct {
		name          string
		page, element Set
		want          string // platform=id@level, ...
	}{
		{"store only", Set{}, Set{}, "meta=111111111111111@store tiktok=" + tiktokID + "@store google_ads=" + gadsID + "@store"},
		{"page overrides store", Set{Meta: "222222222222222"}, Set{}, "meta=222222222222222@page tiktok=" + tiktokID + "@store google_ads=" + gadsID + "@store"},
		{"element overrides page", Set{Meta: "222222222222222"}, Set{Meta: "333333333333333", GoogleAds: gadsConv}, "meta=333333333333333@element tiktok=" + tiktokID + "@store google_ads=" + gadsConv + "@element"},
		{"empty element inherits page", Set{TikTok: "PAGEPIXEL00000000000"}, Set{Meta: ""}, "meta=111111111111111@store tiktok=PAGEPIXEL00000000000@page google_ads=" + gadsID + "@store"},
	} {
		var got []string
		for _, c := range Resolve(store, tc.page, tc.element) {
			got = append(got, fmt.Sprintf("%s=%s@%s", c.Platform, c.ID, c.Level))
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, strings.Join(got, " "), tc.want)
		}
	}
	if got := Resolve(Set{}, Set{}, Set{}); len(got) != 0 {
		t.Errorf("nothing configured resolved %v", got)
	}
}

func TestValidateIDs(t *testing.T) {
	for _, tc := range []struct {
		p  Platform
		id string
		ok bool
	}{
		{Meta, metaID, true}, {Meta, "", true}, {Meta, "12ab", false}, {Meta, "1234567890123456789012", false},
		{TikTok, tiktokID, true}, {TikTok, "c4abcdefghij12345678", false}, {TikTok, "SHORT", false},
		{GoogleAds, gadsID, true}, {GoogleAds, gadsConv, true}, {GoogleAds, "G-ABC123", false}, {GoogleAds, "AW-1<script>", false},
		{Platform("x"), "1", false},
	} {
		if err := ValidateID(tc.p, tc.id); (err == nil) != tc.ok {
			t.Errorf("%s %q: err=%v", tc.p, tc.id, err)
		}
	}
	errs := Set{Meta: "nope", GoogleAds: gadsID}.Validate()
	if len(errs) != 1 || errs[0].Field != "meta" {
		t.Errorf("Validate = %+v", errs)
	}
}

func TestConsentModes(t *testing.T) {
	undecided, granted, declined := Consent{}, Consent{Decided: true, Marketing: true}, Consent{Decided: true}
	for _, tc := range []struct {
		m    Mode
		c    Consent
		want bool
	}{
		{"", undecided, false}, {ModeOptIn, undecided, false}, {ModeOptIn, granted, true}, {ModeOptIn, declined, false},
		{ModeOptOut, undecided, true}, {ModeOptOut, declined, false}, {ModeOff, declined, true},
	} {
		if got := tc.m.Allows(tc.c, Marketing); got != tc.want {
			t.Errorf("%q %+v: %v", tc.m, tc.c, got)
		}
	}
	if !ModeOptIn.Allows(undecided, Necessary) {
		t.Error("necessary denied")
	}
	for _, v := range []string{"v1.a1.m0", "v1.a0.m1"} {
		if ParseConsent(v).String() != v {
			t.Errorf("round trip %s", v)
		}
	}
	if ParseConsent("v1.a1.m1;evil").Decided || ParseConsent("").Decided {
		t.Error("malformed cookie decided")
	}
}

func TestConsentHandler(t *testing.T) {
	h := ConsentHandler()
	post := func(form url.Values, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://shop.example/consent", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := post(url.Values{"choice": {"all"}, "return": {"/sale?x=1"}}, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sale?x=1" {
		t.Fatalf("accept: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	c := rec.Result().Cookies()[0]
	if c.Name != CookieName || ParseConsent(c.Value) != (Consent{Decided: true, Analytics: true, Marketing: true}) || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie %+v", c)
	}
	rec = post(url.Values{"choice": {"necessary"}, "return": {"//evil.example"}}, map[string]string{"Origin": "http://shop.example"})
	if rec.Header().Get("Location") != "/" || ParseConsent(rec.Result().Cookies()[0].Value).Marketing {
		t.Errorf("decline: %s", rec.Header().Get("Location"))
	}
	for _, hdr := range []map[string]string{{"Sec-Fetch-Site": "cross-site"}, {"Origin": "https://evil.example"}} {
		if rec := post(url.Values{"choice": {"all"}}, hdr); rec.Code != http.StatusForbidden {
			t.Errorf("cross-site %v: %d", hdr, rec.Code)
		}
	}
}

func TestNoScriptWithoutIDOrConsent(t *testing.T) {
	nonce := "abcdefghijklmnop1234=="
	store := Set{Meta: metaID}
	for name, in := range map[string]Input{
		"no ids":            {Mode: ModeOff},
		"opt-in undecided":  {Store: store},
		"opt-in declined":   {Store: store, Consent: Consent{Decided: true, Analytics: true}},
		"opt-out declined":  {Mode: ModeOptOut, Store: store, Consent: Consent{Decided: true}},
		"element, no grant": {Elements: []Element{{Ref: "#a", Trigger: "click", Event: Lead, Pixels: Set{TikTok: tiktokID}}}},
	} {
		p := NewPlan(in)
		if p.Load || p.Script(nonce) != "" || p.Platforms() != nil {
			t.Errorf("%s: loads (%s)", name, p.Why)
		}
		if csp := CSP("default-src 'self'", nonce, p.Platforms()); strings.Contains(csp, "https:") {
			t.Errorf("%s: CSP widened: %s", name, csp)
		}
	}
	p := NewPlan(Input{Store: store})
	if !p.NeedsConsent {
		t.Error("undecided visitor with pixels gets no banner")
	}
}

func TestCSP(t *testing.T) {
	nonce := "abcdefghijklmnop1234=="
	base := "default-src 'self'; img-src 'self' data:; object-src 'none'"
	plain := CSP(base, nonce, nil)
	if plain != "default-src 'self'; img-src 'self' data:; object-src 'none'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self' 'nonce-"+nonce+"'" {
		t.Errorf("no pixels: %s", plain)
	}
	px := CSP(base, nonce, []Platform{Meta, GoogleAds})
	for _, want := range []string{"script-src 'self' 'nonce-" + nonce + "' https://connect.facebook.net https://www.googletagmanager.com", "img-src 'self' data: https://www.facebook.com", "frame-src 'self' https://www.googletagmanager.com"} {
		if !strings.Contains(px, want) {
			t.Errorf("pixels CSP lacks %q: %s", want, px)
		}
	}
	if strings.Contains(px, "tiktok") || strings.Contains(px, "unsafe-inline") || strings.Contains(px, "strict-dynamic") {
		t.Errorf("pixels CSP too wide: %s", px)
	}
	if CSP("", "bad nonce'", nil) != "default-src 'self'" {
		t.Error("invalid nonce used")
	}
	if a, b := NewNonce(), NewNonce(); a == b || !ValidNonce(a) {
		t.Error("nonce not random or invalid")
	}
}

func TestPlanReport(t *testing.T) {
	in := Input{
		Consent: Consent{Decided: true, Marketing: true},
		Store:   Set{Meta: metaID, GoogleAds: gadsID},
		Page:    Set{TikTok: tiktokID},
		Elements: []Element{
			{Ref: "#cta/items/0", Trigger: "click", Event: AddToCart, Pixels: Set{GoogleAds: gadsConv}},
			{Ref: "#order", Trigger: "submit", Event: Lead},
		},
		Purchase: &Order{ID: "ord-1", Value: 150000, Currency: "IDR"},
	}
	p := NewPlan(in)
	b, _ := json.Marshal(p)
	report := string(b)
	for _, want := range []string{
		`"trigger":"click #cta/items/0","platform":"google_ads","pixelId":"AW-123456789/AbC-D_efG","level":"element","platformEvent":"conversion","fires":true,"why":"set on the element"`,
		`"trigger":"submit #order","platform":"meta","pixelId":"123456789012345","level":"store","platformEvent":"Lead","fires":true,"why":"element has no ID; inherited from the store default (page empty)"`,
		`"trigger":"submit #order","platform":"google_ads","pixelId":"AW-123456789","level":"store","platformEvent":"conversion","fires":false,"why":"Google Ads conversions need AW-ID/LABEL as send_to"`,
		`"event":"purchase","trigger":"load","platform":"tiktok","pixelId":"C4ABCDEFGHIJ12345678","level":"page","platformEvent":"Purchase","fires":true`,
		`"dedupeKey":"purchase-ord-1"`,
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %s\n%s", want, report)
		}
	}
	if !p.FiresOnLoad(Purchase) {
		t.Fatal("purchase does not fire")
	}
	p.Suppress(Purchase, "already sent")
	if p.FiresOnLoad(Purchase) || strings.Contains(string(p.Script("")), "purchase-ord-1") {
		t.Error("suppressed purchase still fires")
	}
}

func TestPurchaseDedupe(t *testing.T) {
	d := &MemDeduper{}
	ctx := context.Background()
	key := Order{ID: "42"}.DedupeKey()
	first, _ := d.First(ctx, key)
	again, _ := d.First(ctx, key)
	if !first || again {
		t.Errorf("first=%v again=%v", first, again)
	}
}

func TestSecretNeverSerialises(t *testing.T) {
	cred := ServerCredential{Platform: Meta, PixelID: metaID, Token: "EAAB-super-secret"}
	b, _ := json.Marshal(cred)
	for _, s := range []string{string(b), fmt.Sprint(cred), fmt.Sprintf("%+v %#v %q %x", cred, cred, cred.Token, cred.Token)} {
		if strings.Contains(s, "super-secret") {
			t.Errorf("secret leaked: %s", s)
		}
	}
	if cred.Token.Reveal() != "EAAB-super-secret" {
		t.Error("reveal")
	}
}
