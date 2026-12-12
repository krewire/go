package landing

import (
	"context"
	"strconv"

	"github.com/krewire/krewire/web/pixel"
)

// SettingsTab groups the page fields an editor shows together. The tabs
// follow the editor layout: Content, Design, SEO, Global and History.
type SettingsTab struct {
	Name string `json:"name"`
	// Fields are the top-level page JSON fields the tab edits. History
	// edits none: it lists and restores revisions.
	Fields []string `json:"fields"`
}

// SettingsTabs is the page settings layout. Together the fields of all tabs
// are the update allow-list (UpdatableFields).
var SettingsTabs = []SettingsTab{
	{Name: "content", Fields: []string{"title", "description", "lang", "sections"}},
	{Name: "design", Fields: []string{"theme"}},
	{Name: "seo", Fields: []string{"seo"}},
	{Name: "global", Fields: []string{"global", "pixels"}},
	{Name: "history", Fields: nil},
}

// UpdatableFields returns the page fields Update accepts. Everything else in
// a patch (schemaVersion, slug, publish state, revision numbers, unknown
// keys) is ignored, which protects against mass assignment.
func UpdatableFields() []string {
	var out []string
	for _, t := range SettingsTabs {
		out = append(out, t.Fields...)
	}
	return out
}

// StoreSettings are the store-level defaults of a tenant. Pages inherit
// them where their own settings are empty.
type StoreSettings struct {
	// Theme is the default page width and font fed to the renderer.
	Theme Theme `json:"theme,omitzero"`
	// AgentsMayPublish lets edits by AI agents be published without a
	// human. It is off by default: agent edits stay drafts.
	AgentsMayPublish bool `json:"agentsMayPublish,omitempty"`
	// Pixels are the store default pixel IDs (public).
	Pixels pixel.Set `json:"pixels,omitzero"`
	// ConsentMode gates pixels on visitor consent; "" is opt-in.
	ConsentMode pixel.Mode `json:"consentMode,omitempty"`
	// Conversions are server-side conversion credentials. Their tokens
	// are pixel.Secret: never rendered and never serialised.
	Conversions []pixel.ServerCredential `json:"conversions,omitempty"`
}

// Validate checks the store settings; invalid pixel IDs are rejected on
// save.
func (s StoreSettings) Validate() Errors {
	var errs Errors
	if !oneOf(s.Theme.Width, widthValues) {
		errs = append(errs, Error{Path: "/theme/width", Rule: "enum", Message: "width must be one of narrow, default, wide, full"})
	}
	if !oneOf(s.Theme.Font, fontValues) {
		errs = append(errs, Error{Path: "/theme/font", Rule: "enum", Message: "font must be one of sans, serif, mono, display"})
	}
	for _, fe := range s.Pixels.Validate() {
		errs = append(errs, Error{Path: "/pixels/" + fe.Field, Rule: "invalid_pixel_id", Message: fe.Message})
	}
	if !s.ConsentMode.Valid() {
		errs = append(errs, Error{Path: "/consentMode", Rule: "enum", Message: "consentMode must be opt_in, opt_out or off"})
	}
	for i, c := range s.Conversions {
		if err := pixel.ValidateID(c.Platform, c.PixelID); err != nil {
			errs = append(errs, Error{Path: "/conversions/" + strconv.Itoa(i) + "/pixelId", Rule: "invalid_pixel_id", Message: err.Error()})
		}
	}
	return errs
}

// SettingsSource supplies the store settings of a tenant.
type SettingsSource interface {
	StoreSettings(ctx context.Context, tenant string) (StoreSettings, error)
}
