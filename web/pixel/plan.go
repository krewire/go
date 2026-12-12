package pixel

import (
	"fmt"
	"slices"
	"strings"
)

// Element is a button or form that fires an event when used.
type Element struct {
	// Ref locates the element in the page, e.g. "#cta/items/0".
	Ref string `json:"ref"`
	// Trigger is "click" or "submit".
	Trigger string `json:"trigger"`
	Event   Event  `json:"event"`
	// Pixels are the element-level IDs; empty ones inherit.
	Pixels Set `json:"pixels,omitzero"`
}

// Input is everything NewPlan needs for one page view.
type Input struct {
	Mode     Mode
	Consent  Consent
	Store    Set
	Page     Set
	Elements []Element
	// Purchase is set on the order success page.
	Purchase *Order
}

// Fire is one platform event the page may send.
type Fire struct {
	Event Event `json:"event"`
	// Trigger is "load" or "<click|submit> <ref>".
	Trigger       string   `json:"trigger"`
	Platform      Platform `json:"platform"`
	PixelID       string   `json:"pixelId"`
	Level         Level    `json:"level"`
	PlatformEvent string   `json:"platformEvent"`
	Fires         bool     `json:"fires"`
	Why           string   `json:"why"`
	DedupeKey     string   `json:"dedupeKey,omitempty"`
}

// Plan is what loads and fires on one page view. Marshalled to JSON it is
// the pixel debug report: which pixels and events fire, the level each comes
// from, and why (fallbacks included). It holds public IDs only.
type Plan struct {
	Mode    Mode    `json:"mode"`
	Consent Consent `json:"consent"`
	// Load reports whether any pixel script is emitted.
	Load bool   `json:"load"`
	Why  string `json:"why"`
	// NeedsConsent asks for the consent banner: pixels exist but the
	// visitor has not chosen yet.
	NeedsConsent bool          `json:"needsConsent"`
	Pixels       []PixelConfig `json:"pixels"`
	Fires        []Fire        `json:"fires"`
	order        *Order
	events       []Event
}

// NewPlan decides what loads and fires.
func NewPlan(in Input) Plan {
	mode := in.Mode
	if mode == "" {
		mode = ModeOptIn
	}
	p := Plan{Mode: mode, Consent: in.Consent, order: in.Purchase}
	seen := map[string]bool{}
	add := func(c PixelConfig) {
		if k := string(c.Platform) + "\x00" + c.ID; !seen[k] {
			seen[k] = true
			p.Pixels = append(p.Pixels, c)
		}
	}
	page := Resolve(in.Store, in.Page, Set{})
	for _, c := range page {
		add(c)
	}
	type elemRes struct {
		el  Element
		res []PixelConfig
	}
	var elems []elemRes
	for _, el := range in.Elements {
		res := Resolve(in.Store, in.Page, el.Pixels)
		for _, c := range res {
			add(c)
		}
		elems = append(elems, elemRes{el, res})
		if !slices.Contains(p.events, el.Event) {
			p.events = append(p.events, el.Event)
		}
	}
	allowed := mode.Allows(in.Consent, Marketing)
	switch {
	case len(p.Pixels) == 0:
		p.Why = "no pixel ID at element, page or store level"
	case !allowed:
		p.Why = fmt.Sprintf("consent mode %s: marketing consent not granted", mode)
		p.NeedsConsent = !in.Consent.Decided
	default:
		p.Load = true
		p.Why = fmt.Sprintf("consent mode %s allows marketing", mode)
	}
	fire := func(ev Event, trigger string, c PixelConfig, why, key string) {
		f := Fire{Event: ev, Trigger: trigger, Platform: c.Platform, PixelID: c.ID, Level: c.Level, Fires: p.Load, Why: why, DedupeKey: key}
		m, ok := EventNames[ev][c.Platform]
		switch {
		case !ok:
			f.Fires, f.Why = false, "no mapping for this event on "+string(c.Platform)
		case c.Platform == GoogleAds && ev != PageView && !strings.Contains(c.ID, "/"):
			f.Fires, f.Why = false, "Google Ads conversions need AW-ID/LABEL as send_to"
		case !p.Load:
			f.Why = p.Why
		}
		f.PlatformEvent = m.Name
		p.Fires = append(p.Fires, f)
	}
	for _, c := range page {
		fire(PageView, "load", c, c.Reason, "")
	}
	if in.Purchase != nil {
		for _, c := range page {
			fire(Purchase, "load", c, c.Reason+"; once per order", in.Purchase.DedupeKey())
		}
	}
	for _, e := range elems {
		for _, c := range e.res {
			why := c.Reason
			if c.Level != LevelElement {
				why = "element has no ID; " + why
			}
			fire(e.el.Event, e.el.Trigger+" "+e.el.Ref, c, why, "")
		}
	}
	return p
}

// FiresOnLoad reports whether the page sends ev on load.
func (p Plan) FiresOnLoad(ev Event) bool {
	for _, f := range p.Fires {
		if f.Event == ev && f.Trigger == "load" && f.Fires {
			return true
		}
	}
	return false
}

// Suppress stops ev from firing on load, recording why (for example a
// purchase already sent for this order).
func (p *Plan) Suppress(ev Event, why string) {
	for i := range p.Fires {
		if f := &p.Fires[i]; f.Event == ev && f.Trigger == "load" && f.Fires {
			f.Fires, f.Why = false, why
		}
	}
	if ev == Purchase {
		p.order = nil
	}
}

// Platforms returns the platforms whose scripts load, for the CSP.
func (p Plan) Platforms() []Platform {
	if !p.Load {
		return nil
	}
	var out []Platform
	for _, pl := range Platforms {
		for _, c := range p.Pixels {
			if c.Platform == pl {
				out = append(out, pl)
				break
			}
		}
	}
	return out
}
