package mail

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"

	"github.com/krewire/krewire/errs"
)

//go:embed smtp_presets.json
var smtpPresetsJSON []byte

// SMTPPresetPort is an alternative port and encryption a provider documents.
type SMTPPresetPort struct {
	Port       int            `json:"port"`
	Encryption SMTPEncryption `json:"encryption"`
}

// SMTPPreset is connection data for a common SMTP provider. Presets are data
// (smtp_presets.json), never credentials: Config fills in the account's own
// username and password. Verified reports whether the values were checked
// against the provider's official docs (see Docs); an unverified preset is a
// configurable example that must be verified against provider docs.
type SMTPPreset struct {
	Name         string           `json:"name"`
	Label        string           `json:"label"`
	Host         string           `json:"host"`
	Port         int              `json:"port"`
	Encryption   SMTPEncryption   `json:"encryption"`
	Alternatives []SMTPPresetPort `json:"alternatives,omitempty"`
	Verified     bool             `json:"verified"`
	Docs         string           `json:"docs"`
	Notes        string           `json:"notes"`
}

var smtpPresets = func() map[string]SMTPPreset {
	var list []SMTPPreset
	if err := json.Unmarshal(smtpPresetsJSON, &list); err != nil {
		panic("mail: invalid embedded smtp_presets.json: " + err.Error())
	}
	out := make(map[string]SMTPPreset, len(list))
	for _, p := range list {
		out[p.Name] = p
	}
	return out
}()

// SMTPPresets returns every known preset, sorted by name.
func SMTPPresets() []SMTPPreset {
	out := make([]SMTPPreset, 0, len(smtpPresets))
	for _, p := range smtpPresets {
		p.Alternatives = append([]SMTPPresetPort(nil), p.Alternatives...)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// LookupSMTPPreset returns the preset with the given name (case-insensitive).
func LookupSMTPPreset(name string) (SMTPPreset, bool) {
	p, ok := smtpPresets[strings.ToLower(strings.TrimSpace(name))]
	p.Alternatives = append([]SMTPPresetPort(nil), p.Alternatives...)
	return p, ok
}

// Config builds an SMTPConfig from the preset and the account's credentials.
// It fails when the preset has no host (an unverified example), so a guessed
// host is never dialled.
func (p SMTPPreset) Config(username, password string) (SMTPConfig, error) {
	if p.Host == "" {
		return SMTPConfig{}, errs.UsageError("mail: smtp preset " + p.Name + " has no host; verify against provider docs and set SMTPConfig.Host")
	}
	return SMTPConfig{Host: p.Host, Port: p.Port, Encryption: p.Encryption, Username: username, Password: password}, nil
}
