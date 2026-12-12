package landing

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/krewire/krewire/web/pixel"
	"github.com/krewire/krewire/web/ssg"
)

const (
	metaStore  = "111111111111111"
	metaButton = "333333333333333"
	tiktokPage = "C4ABCDEFGHIJ12345678"
	gadsButton = "AW-123456789/AbC-D_efG"
	testNonce  = "dGVzdC1ub25jZS0xMjM0NTY="
	storeToken = "EAAB-conversion-api-token"
)

func trackedStore() StoreSettings {
	return StoreSettings{
		Pixels:      pixel.Set{Meta: metaStore},
		Conversions: []pixel.ServerCredential{{Platform: pixel.Meta, PixelID: metaStore, Token: storeToken}},
	}
}

// trackedPage sets a TikTok pixel on the page, a Google Ads conversion on
// one button and leaves the form to inherit.
func trackedPage() Page {
	return Page{SchemaVersion: SchemaVersion, Slug: "index", Title: "Promo", Pixels: pixel.Set{TikTok: tiktokPage}, Sections: []Section{
		{ID: "cta", Type: "buttons", Props: map[string]any{"items": []any{
			map[string]any{"label": "Buy", "link": map[string]any{"kind": "home"}, "event": "begin_checkout", "pixelMeta": metaButton, "pixelGoogleAds": gadsButton},
			map[string]any{"label": "Plain", "link": map[string]any{"kind": "home"}},
		}}},
		{ID: "order", Type: "order_form", Props: map[string]any{"event": "lead"}},
	}}
}

func trackedRequest(consent pixel.Consent) Request {
	s := trackedStore()
	return Request{Tenant: "acme", Pixels: s.Pixels, ConsentMode: s.ConsentMode, Consent: consent, Nonce: testNonce, ConsentAction: "/consent", Path: "/"}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs (run go test -update)", name)
	}
}

var thirdParty = regexp.MustCompile(`facebook|tiktok\.com|googletagmanager|fbq|ttq|gtag`)

func TestPixelGoldenWithAndWithoutConsent(t *testing.T) {
	r := mustRenderer(t)
	without := render(t, r, trackedRequest(pixel.Consent{}), trackedPage())
	golden(t, "tracking_no_consent.golden.html", without)
	if m := thirdParty.FindString(without); m != "" {
		t.Errorf("pixel script emitted before consent: %q", m)
	}
	if !strings.Contains(without, `<form method="post" action="/consent">`) {
		t.Error("no consent banner")
	}
	granted := pixel.Consent{Decided: true, Marketing: true}
	with := render(t, r, trackedRequest(granted), trackedPage())
	golden(t, "tracking_consent.golden.html", with)
	for _, want := range []string{
		`<script async nonce="` + testNonce + `" src="https://www.googletagmanager.com/gtag/js?id=AW-123456789"></script>`,
		`w.fbq("trackSingle","` + metaStore + `","PageView");`,
		`w.ttq.instance("` + tiktokPage + `").page();`,
		// Element → page → store: the button keeps its own Meta and Google
		// IDs and inherits TikTok from the page; the form inherits both.
		`data-kiw-event="begin_checkout" data-kiw-px-meta="` + metaButton + `" data-kiw-px-tiktok="` + tiktokPage + `" data-kiw-px-google-ads="` + gadsButton + `"`,
		`data-kiw-event="lead" data-kiw-px-meta="` + metaStore + `" data-kiw-px-tiktok="` + tiktokPage + `">`,
	} {
		if !strings.Contains(with, want) {
			t.Errorf("with consent lacks %s", want)
		}
	}
	if strings.Contains(with, "/consent") || strings.Count(with, "data-kiw-event=\"") != 2 {
		t.Error("banner after consent or stray event attributes")
	}
	declined := render(t, r, trackedRequest(pixel.Consent{Decided: true, Analytics: true}), trackedPage())
	if thirdParty.MatchString(declined) || strings.Contains(declined, "/consent") {
		t.Error("declined visitor gets pixels or the banner again")
	}
}

func trackedHandler(t *testing.T, purchase func(*http.Request) *pixel.Order) http.Handler {
	t.Helper()
	e, store := newEditor(t)
	if err := store.SetStoreSettings("acme", trackedStore()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Page{trackedPage(), {SchemaVersion: SchemaVersion, Slug: "thanks", Title: "Thanks"}} {
		rec := mustCreate(t, e, p)
		if _, err := e.Publish(bg, human, "acme", p.Slug, rec.Version); err != nil {
			t.Fatal(err)
		}
	}
	r, err := NewRenderer(Options{Dedupe: &pixel.MemDeduper{}})
	if err != nil {
		t.Fatal(err)
	}
	return r.Handler(HandlerOptions{Store: e, CSP: "default-src 'self'", ConsentAction: "/consent", Purchase: purchase,
		Tenant: func(*http.Request) (string, error) { return "acme", nil }})
}

func TestHandlerNonceAndCSP(t *testing.T) {
	h := trackedHandler(t, nil)
	granted := pixel.CookieName + "=" + (pixel.Consent{Decided: true, Marketing: true}).String()
	nonceRe := regexp.MustCompile(`script-src 'self' 'nonce-([^']+)'`)

	res := serve(t, h, "/", "", "")
	csp := res.Header().Get("Content-Security-Policy")
	m := nonceRe.FindStringSubmatch(csp)
	if m == nil || strings.Contains(csp, "https:") {
		t.Fatalf("no consent: script-src widened or no nonce: %s", csp)
	}
	if strings.Contains(res.Body.String(), "<script>") || !strings.Contains(res.Body.String(), `<style nonce="`+m[1]+`">`) {
		t.Error("inline script or style without the nonce")
	}
	if res.Header().Get("Cache-Control") != "private, no-store" {
		t.Error("consent-dependent page is cacheable")
	}

	res = serve(t, h, "/", "", granted)
	csp = res.Header().Get("Content-Security-Policy")
	m2 := nonceRe.FindStringSubmatch(csp)
	if m2 == nil || m2[1] == m[1] {
		t.Fatalf("nonce not per request: %s", csp)
	}
	for _, want := range []string{"https://connect.facebook.net", "https://analytics.tiktok.com", "https://www.googletagmanager.com"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	body := res.Body.String()
	if n := strings.Count(body, "<script"); n != strings.Count(body, `<script nonce="`+m2[1]+`"`)+strings.Count(body, `<script async nonce="`+m2[1]+`"`) {
		t.Error("a script misses the response nonce")
	}

	// In a store without pixels, script-src stays at 'self' plus the nonce
	// even with consent.
	e, _ := newEditor(t)
	rec := mustCreate(t, e, textPage("index", "Plain", "x"))
	e.Publish(bg, human, "acme", "index", rec.Version)
	plain := mustRenderer(t).Handler(HandlerOptions{Store: e, CSP: "default-src 'self'", Tenant: func(*http.Request) (string, error) { return "acme", nil }})
	res = serve(t, plain, "/", "", granted)
	if csp := res.Header().Get("Content-Security-Policy"); strings.Contains(csp, "https:") || !nonceRe.MatchString(csp) {
		t.Errorf("page without pixels widens CSP: %s", csp)
	}
	if res.Header().Get("Cache-Control") != "" {
		t.Error("page without pixels marked private")
	}
}

// TestStaticExportHasNoPixels: a static file has no visitor consent, so
// under opt-in it carries neither pixels nor a banner.
func TestStaticExportHasNoPixels(t *testing.T) {
	e, store := newEditor(t)
	if err := store.SetStoreSettings("acme", trackedStore()); err != nil {
		t.Fatal(err)
	}
	rec := mustCreate(t, e, trackedPage())
	if _, err := e.Publish(bg, human, "acme", "index", rec.Version); err != nil {
		t.Fatal(err)
	}
	site := ssg.New()
	if _, err := mustRenderer(t).Export(bg, e, "acme", site); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := site.Build(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if thirdParty.Match(b) || strings.Contains(string(b), "kiw-consent") {
		t.Error("static export carries pixels or the consent banner")
	}
}

func TestPurchaseFiresOncePerOrder(t *testing.T) {
	h := trackedHandler(t, func(r *http.Request) *pixel.Order {
		if id := r.URL.Query().Get("order"); id != "" {
			return &pixel.Order{ID: id, Value: 250000, Currency: "IDR"}
		}
		return nil
	})
	granted := pixel.CookieName + "=" + (pixel.Consent{Decided: true, Marketing: true}).String()
	first := serve(t, h, "/thanks?order=INV-1", "", granted).Body.String()
	if !strings.Contains(first, `"Purchase",{"currency":"IDR","value":250000},{eventID:k}`) || !strings.Contains(first, `})("purchase-INV-1");`) {
		t.Fatalf("purchase not fired: %s", first)
	}
	if reload := serve(t, h, "/thanks?order=INV-1", "", granted).Body.String(); strings.Contains(reload, "purchase-INV-1") {
		t.Error("purchase fires again on reload")
	}
	if other := serve(t, h, "/thanks?order=INV-2", "", granted).Body.String(); !strings.Contains(other, "purchase-INV-2") {
		t.Error("second order has no purchase event")
	}
	// Without consent nothing fires and the order is not marked as sent.
	serve(t, h, "/thanks?order=INV-3", "", "")
	if later := serve(t, h, "/thanks?order=INV-3", "", granted).Body.String(); !strings.Contains(later, "purchase-INV-3") {
		t.Error("purchase lost after a consent-blocked view")
	}
}

func TestInvalidPixelIDsRejectedOnSave(t *testing.T) {
	e, store := newEditor(t)
	var ve *ValidationError
	if err := store.SetStoreSettings("acme", StoreSettings{Pixels: pixel.Set{Meta: "not-a-pixel"}}); !errors.As(err, &ve) || !hasRule(ve.Errors, "/pixels/meta", "invalid_pixel_id") {
		t.Errorf("store: %v", err)
	}
	p := trackedPage()
	p.Pixels.GoogleAds = "G-12345"
	items := p.Sections[0].Props["items"].([]any)
	items[0].(map[string]any)["pixelMeta"] = "<script>"
	if _, err := e.Create(bg, human, "acme", p); !errors.As(err, &ve) ||
		!hasRule(ve.Errors, "/pixels/googleAds", "invalid_pixel_id") || !hasRule(ve.Errors, "/sections/0/props/items/0/pixelMeta", "invalid_pixel_id") {
		t.Errorf("page: %v", err)
	}
}

// secretsIn collects the values of every pixel.Secret (and every field
// tagged secret:"true") reachable from v.
func secretsIn(v reflect.Value, out *[]string) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			secretsIn(v.Elem(), out)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			secretsIn(v.Index(i), out)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if f := v.Type().Field(i); f.Tag.Get("secret") == "true" || f.Type == reflect.TypeOf(pixel.Secret("")) {
				if s := v.Field(i).String(); s != "" {
					*out = append(*out, s)
				}
				continue
			}
			secretsIn(v.Field(i), out)
		}
	}
}

func TestSecretsNeverReachPublicOutput(t *testing.T) {
	settings := trackedStore()
	var secrets []string
	secretsIn(reflect.ValueOf(settings), &secrets)
	if len(secrets) != 1 || secrets[0] != storeToken {
		t.Fatalf("scanner found %v", secrets)
	}
	e, store := newEditor(t)
	if err := store.SetStoreSettings("acme", settings); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, e, trackedPage())
	file, err := e.Export(bg, "acme", "index")
	if err != nil {
		t.Fatal(err)
	}
	res, err := mustRenderer(t).RenderPage(bg, trackedRequest(pixel.Consent{Decided: true, Marketing: true}), trackedPage())
	if err != nil {
		t.Fatal(err)
	}
	outputs := map[string][]byte{
		"html":           res.HTML,
		"export":         file,
		"page props":     mustJSON(trackedPage()),
		"store settings": mustJSON(settings),
		"pixel report":   mustJSON(res.Pixels),
		"render request": mustJSON(trackedRequest(pixel.Consent{})),
		"revision":       mustJSON(firstRevision(t, e)),
	}
	for name, b := range outputs {
		for _, s := range secrets {
			if strings.Contains(string(b), s) {
				t.Errorf("%s contains a secret", name)
			}
		}
	}
}

func firstRevision(t *testing.T, e *Editor) Revision {
	t.Helper()
	h, err := e.History(bg, "acme", "index")
	if err != nil || len(h) == 0 {
		t.Fatal("no history", err)
	}
	return h[0]
}

func TestPixelDebugReport(t *testing.T) {
	res, err := mustRenderer(t).RenderPage(bg, trackedRequest(pixel.Consent{}), trackedPage())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res.Pixels)
	for _, want := range []string{
		`"load":false,"why":"consent mode opt_in: marketing consent not granted","needsConsent":true`,
		`"trigger":"click #cta/items/0","platform":"google_ads","pixelId":"` + gadsButton + `","level":"element","platformEvent":"conversion","fires":false`,
		`"trigger":"submit #order","platform":"meta","pixelId":"` + metaStore + `","level":"store","platformEvent":"Lead"`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("report lacks %s\n%s", want, b)
		}
	}
	res, _ = mustRenderer(t).RenderPage(bg, trackedRequest(pixel.Consent{Decided: true, Marketing: true}), trackedPage())
	if b, _ := json.Marshal(res.Pixels); !strings.Contains(string(b), `"trigger":"submit #order","platform":"meta","pixelId":"`+metaStore+`","level":"store","platformEvent":"Lead","fires":true,"why":"element has no ID; inherited from the store default (page empty)"`) {
		t.Errorf("granted report: %s", b)
	}
}
