// Package pixel attaches advertising pixels (Meta, TikTok, Google Ads) to
// pages, gated by visitor consent, without leaking store secrets.
//
// Pixel IDs are set per level: store default, page, and element (button or
// form). Resolve picks the most specific non-empty ID; an empty string means
// "inherit". Neutral events (page_view, lead, purchase, ...) map to each
// platform's own event names through the EventNames data table, which cites
// the provider docs. NewPlan decides what loads and fires for one request;
// nothing third-party is emitted without an ID and, where the consent mode
// requires it, marketing consent. Bootstrap scripts carry a per-request CSP
// nonce, and CSP widens script-src only for pages that load pixels.
//
// Values that were not verifiable against provider docs are marked
// "verify against provider docs" and are package variables, so a deployment
// can correct them without a code change.
package pixel

import (
	"fmt"
	"regexp"
)

// Platform is an advertising platform.
type Platform string

// Supported platforms.
const (
	Meta      Platform = "meta"
	TikTok    Platform = "tiktok"
	GoogleAds Platform = "google_ads"
)

// Platforms lists the supported platforms in output order.
var Platforms = []Platform{Meta, TikTok, GoogleAds}

// Provider documentation the tables below were checked against.
const (
	DocMetaBaseCode   = "https://developers.facebook.com/docs/meta-pixel/get-started"
	DocMetaEvents     = "https://developers.facebook.com/docs/meta-pixel/reference"
	DocMetaAdvanced   = "https://developers.facebook.com/docs/meta-pixel/advanced"
	DocTikTokEvents   = "https://ads.tiktok.com/help/article/standard-events-parameters?lang=en"
	DocTikTokRenamed  = "https://ads.tiktok.com/help/article/how-to-adopt-tiktoks-updated-standard-events?lang=en"
	DocTikTokGTM      = "https://github.com/tiktok/gtm-template-pixel"
	DocGoogleTag      = "https://support.google.com/google-ads/answer/7548399?hl=en"
	DocGoogleConvert  = "https://support.google.com/google-ads/answer/6331304?hl=en"
	DocGoogleCSP      = "https://developers.google.com/tag-platform/security/guides/csp"
	DocGoogleConsent  = "https://developers.google.com/tag-platform/devguides/consent"
	VerifyProviderDoc = "verify against provider docs"
)

// Spec describes one platform: the public ID format and the CSP sources its
// scripts need.
type Spec struct {
	Name string
	// IDPattern validates a public pixel ID.
	IDPattern *regexp.Regexp
	// IDNote documents where the pattern comes from.
	IDNote string
	// CSP lists the sources to add per directive when the pixel loads.
	CSP map[string][]string
	// CSPNote documents where the sources come from.
	CSPNote string
}

// Specs is the platform table. Patterns and CSP sources a provider does not
// document are marked VerifyProviderDoc.
var Specs = map[Platform]*Spec{
	Meta: {
		Name:      "Meta Pixel",
		IDPattern: regexp.MustCompile(`^[0-9]{10,20}$`),
		IDNote:    "numeric pixel ID; length not documented, " + VerifyProviderDoc,
		CSP: map[string][]string{
			"script-src":  {"https://connect.facebook.net"},
			"img-src":     {"https://www.facebook.com"},
			"connect-src": {"https://www.facebook.com", "https://connect.facebook.net"},
		},
		CSPNote: "loader host from " + DocMetaBaseCode + "; beacon hosts " + VerifyProviderDoc,
	},
	TikTok: {
		Name:      "TikTok Pixel",
		IDPattern: regexp.MustCompile(`^[A-Z0-9]{20}$`),
		IDNote:    "20-character pixel code; " + VerifyProviderDoc,
		CSP: map[string][]string{
			"script-src":  {"https://analytics.tiktok.com"},
			"img-src":     {"https://analytics.tiktok.com"},
			"connect-src": {"https://analytics.tiktok.com"},
		},
		CSPNote: VerifyProviderDoc,
	},
	GoogleAds: {
		Name: "Google Ads",
		// AW-<conversion id>, optionally /<conversion label> for the
		// send_to of conversion events.
		IDPattern: regexp.MustCompile(`^AW-[0-9]{6,15}(/[A-Za-z0-9_-]{1,64})?$`),
		IDNote:    "TAG_ID or TAG_ID/CONVERSION_LABEL per " + DocGoogleConvert + "; digit count " + VerifyProviderDoc,
		CSP: map[string][]string{
			"script-src":  {"https://www.googletagmanager.com", "https://www.googleadservices.com", "https://www.google.com"},
			"img-src":     {"https://www.googletagmanager.com", "https://www.googleadservices.com", "https://googleads.g.doubleclick.net", "https://pagead2.googlesyndication.com", "https://www.google.com"},
			"connect-src": {"https://www.googletagmanager.com", "https://www.googleadservices.com", "https://googleads.g.doubleclick.net", "https://pagead2.googlesyndication.com", "https://www.google.com", "https://ad.doubleclick.net"},
			"frame-src":   {"https://www.googletagmanager.com"},
		},
		CSPNote: "Google Ads conversion directives from " + DocGoogleCSP + "; country google.<TLD> hosts must be added per site",
	},
}

// Script URLs of the platform loaders.
var (
	// MetaLoaderURL is the fbevents.js URL of the base code (DocMetaBaseCode).
	MetaLoaderURL = "https://connect.facebook.net/en_US/fbevents.js"
	// TikTokLoaderURL is the events.js URL of the TikTok base code;
	// VerifyProviderDoc (the base code is copied from Events Manager).
	TikTokLoaderURL = "https://analytics.tiktok.com/i18n/pixel/events.js"
	// GoogleTagURL is the gtag.js URL (DocGoogleTag); the tag ID is appended.
	GoogleTagURL = "https://www.googletagmanager.com/gtag/js?id="
)

// Event is a neutral event mapped to each platform's own event name.
type Event string

// Neutral events.
const (
	PageView      Event = "page_view"
	ViewContent   Event = "view_content"
	AddToCart     Event = "add_to_cart"
	BeginCheckout Event = "begin_checkout"
	Lead          Event = "lead"
	Purchase      Event = "purchase"
)

// ElementEvents are the events a button or form can fire. Purchase is not
// one: it fires once per order on the success page (Input.Purchase).
var ElementEvents = []Event{ViewContent, AddToCart, BeginCheckout, Lead}

// Mapping is a platform event name and the doc it was checked against.
type Mapping struct {
	Name     string `json:"name"`
	Source   string `json:"source"`
	Verified bool   `json:"verified"`
}

// GoogleConversion is the gtag event name every Google Ads conversion uses;
// the conversion is chosen by send_to ("AW-ID/LABEL").
const GoogleConversion = "conversion"

// EventNames maps neutral events to platform events. TikTok renamed
// SubmitForm to Lead and CompletePayment to Purchase for web events from
// 2025-05-01 (DocTikTokRenamed). Page views use each base code's own call
// (fbq track PageView, ttq.page, gtag config).
var EventNames = map[Event]map[Platform]Mapping{
	PageView: {
		Meta:      {"PageView", DocMetaBaseCode, true},
		TikTok:    {"page", "ttq.page() in the base code; " + VerifyProviderDoc, false},
		GoogleAds: {"config", DocGoogleTag, true},
	},
	ViewContent: {
		Meta:      {"ViewContent", DocMetaEvents, true},
		TikTok:    {"ViewContent", DocTikTokEvents, true},
		GoogleAds: {GoogleConversion, DocGoogleConvert, true},
	},
	AddToCart: {
		Meta:      {"AddToCart", DocMetaEvents, true},
		TikTok:    {"AddToCart", DocTikTokEvents, true},
		GoogleAds: {GoogleConversion, DocGoogleConvert, true},
	},
	BeginCheckout: {
		Meta:      {"InitiateCheckout", DocMetaEvents, true},
		TikTok:    {"InitiateCheckout", DocTikTokEvents, true},
		GoogleAds: {GoogleConversion, DocGoogleConvert, true},
	},
	Lead: {
		Meta:      {"Lead", DocMetaEvents, true},
		TikTok:    {"Lead", DocTikTokRenamed, true},
		GoogleAds: {GoogleConversion, DocGoogleConvert, true},
	},
	Purchase: {
		Meta:      {"Purchase", DocMetaEvents, true},
		TikTok:    {"Purchase", DocTikTokRenamed, true},
		GoogleAds: {GoogleConversion, DocGoogleConvert, true},
	},
}

// Set holds the public pixel IDs of one level. An empty ID inherits the
// next level up. It never holds secrets.
type Set struct {
	Meta      string `json:"meta,omitempty"`
	TikTok    string `json:"tiktok,omitempty"`
	GoogleAds string `json:"googleAds,omitempty"`
}

// ID returns the ID of a platform.
func (s Set) ID(p Platform) string {
	switch p {
	case Meta:
		return s.Meta
	case TikTok:
		return s.TikTok
	case GoogleAds:
		return s.GoogleAds
	}
	return ""
}

// FieldError is a rejected pixel ID; Field is the JSON field name.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidateID checks a public ID against the platform format. Empty is valid
// (inherit).
func ValidateID(p Platform, id string) error {
	spec, ok := Specs[p]
	if !ok {
		return fmt.Errorf("pixel: unknown platform %q", p)
	}
	if id != "" && !spec.IDPattern.MatchString(id) {
		return fmt.Errorf("%s ID %q does not match %s", spec.Name, id, spec.IDPattern)
	}
	return nil
}

// Validate checks every ID of the set.
func (s Set) Validate() []FieldError {
	var out []FieldError
	for _, f := range []struct {
		field string
		p     Platform
	}{{"meta", Meta}, {"tiktok", TikTok}, {"googleAds", GoogleAds}} {
		if err := ValidateID(f.p, s.ID(f.p)); err != nil {
			out = append(out, FieldError{Field: f.field, Message: err.Error()})
		}
	}
	return out
}

// Level is where a pixel ID was set.
type Level string

// Levels, most specific first.
const (
	LevelElement Level = "element"
	LevelPage    Level = "page"
	LevelStore   Level = "store"
)

// PixelConfig is a resolved pixel: platform, public ID, the level it comes
// from and why.
type PixelConfig struct {
	Platform Platform `json:"platform"`
	ID       string   `json:"id"`
	Level    Level    `json:"level"`
	Reason   string   `json:"reason"`
}

// Resolve returns one PixelConfig per platform that has an ID at some
// level, looking element → page → store. Pass a zero element Set to resolve
// the page level.
func Resolve(store, page, element Set) []PixelConfig {
	var out []PixelConfig
	for _, p := range Platforms {
		switch {
		case element.ID(p) != "":
			out = append(out, PixelConfig{p, element.ID(p), LevelElement, "set on the element"})
		case page.ID(p) != "":
			out = append(out, PixelConfig{p, page.ID(p), LevelPage, "set on the page"})
		case store.ID(p) != "":
			out = append(out, PixelConfig{p, store.ID(p), LevelStore, "inherited from the store default (page empty)"})
		}
	}
	return out
}
