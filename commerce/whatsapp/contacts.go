package whatsapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/krewire/krewire/commerce"
)

// Consent is a contact's permission to receive broadcasts.
type Consent string

const (
	ConsentUnknown  Consent = ""          // never asked: no broadcasts
	ConsentOptedIn  Consent = "opted_in"  // explicit opt-in recorded
	ConsentOptedOut Consent = "opted_out" // opted out: never broadcast
)

// Contact is a customer of one store on WhatsApp. Phone is E.164.
type Contact struct {
	StoreID       string    `json:"store_id"`
	Phone         string    `json:"phone"`
	Name          string    `json:"name,omitempty"`
	Consent       Consent   `json:"consent,omitempty"`
	ConsentAt     time.Time `json:"consent_at,omitzero"`
	ConsentSource string    `json:"consent_source,omitempty"` // "keyword", "checkout", "staff:<id>"...
	Tags          []string  `json:"tags,omitempty"`
}

// ContactStore persists contacts per store. GetContact returns ErrNotFound
// for an unknown (store, phone).
type ContactStore interface {
	GetContact(ctx context.Context, storeID, phone string) (Contact, error)
	PutContact(ctx context.Context, c Contact) error
	ListContacts(ctx context.Context, storeID string) ([]Contact, error)
}

// Keywords are the inbound messages that change consent. A message matches
// when, ignoring case, surrounding spaces and punctuation, it equals one of
// the keywords, so "Stop!" opts out but "please don't stop" does not.
type Keywords struct {
	OptOut []string `json:"opt_out"`
	OptIn  []string `json:"opt_in"`
}

// DefaultKeywords covers English and Indonesian. Stores configure their own.
var DefaultKeywords = Keywords{
	OptOut: []string{"STOP", "UNSUBSCRIBE", "BERHENTI", "STOP PROMO"},
	OptIn:  []string{"START", "SUBSCRIBE", "MULAI"},
}

// Match returns the consent a message expresses, or ConsentUnknown.
func (k Keywords) Match(text string) Consent {
	n := normKeyword(text)
	if n == "" {
		return ConsentUnknown
	}
	eq := func(w string) bool { return normKeyword(w) == n }
	switch {
	case slices.ContainsFunc(k.OptOut, eq):
		return ConsentOptedOut
	case slices.ContainsFunc(k.OptIn, eq):
		return ConsentOptedIn
	}
	return ConsentUnknown
}

func normKeyword(s string) string {
	s = strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) })
	return strings.ToUpper(strings.Join(strings.Fields(s), " "))
}

// SetConsent records consent for a contact (creating it), normalising the
// phone. A change older than the recorded one is ignored, so a replayed or
// late message never undoes a newer decision; at the same instant an
// opt-out wins.
func SetConsent(ctx context.Context, cs ContactStore, storeID, phone string, c Consent, source string, at time.Time) (Contact, error) {
	p, err := commerce.NormalizePhone(phone)
	if err != nil {
		return Contact{}, err
	}
	ct, err := cs.GetContact(ctx, storeID, p)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Contact{}, err
	}
	if at.Before(ct.ConsentAt) || (at.Equal(ct.ConsentAt) && ct.Consent == ConsentOptedOut) {
		return ct, nil
	}
	ct.StoreID, ct.Phone = storeID, p
	ct.Consent, ct.ConsentAt, ct.ConsentSource = c, at, source
	return ct, cs.PutContact(ctx, ct)
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
