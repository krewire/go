package whatsapp

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/krewire/krewire/commerce"
)

// Broadcast sends one approved template to the opted-in contacts of a
// store. Template.To is ignored; each parameter Text may use the commerce
// template variables of the customer and store contexts ({{buyer_name}},
// {{buyer_first_name}}, {{buyer_phone}}, {{store_name}}), rendered per
// recipient and failing on unknown variables.
type Broadcast struct {
	ID       string          `json:"id"`
	StoreID  string          `json:"store_id"`
	Sender   string          `json:"sender"`
	Template TemplateMessage `json:"template"`
	// Tags limits the audience to contacts with any of the tags; empty
	// means every opted-in contact.
	Tags       []string          `json:"tags,omitempty"`
	Values     map[string]string `json:"values,omitempty"` // store-level values such as store_name
	Author     Staff             `json:"author"`
	Audience   int               `json:"audience"`
	ApprovedBy string            `json:"approved_by,omitempty"`
	ApprovedAt time.Time         `json:"approved_at,omitzero"`
	CreatedAt  time.Time         `json:"created_at"`
}

// ApprovalRequest is what a human sees before a broadcast is sent.
type ApprovalRequest struct {
	BroadcastID string `json:"broadcast_id"`
	StoreID     string `json:"store_id"`
	Author      Staff  `json:"author"`
	Template    string `json:"template"`
	Audience    int    `json:"audience"`
	Threshold   int    `json:"threshold"`
	// Sample is the first recipients' rendered body parameters, for review.
	Sample [][]string `json:"sample,omitempty"`
}

// Approval is a human decision. Approver identifies the human and is
// recorded on the broadcast; an approval without one, or by the agent that
// launched the broadcast, is rejected.
type Approval struct {
	Approved bool   `json:"approved"`
	Approver string `json:"approver"`
	Note     string `json:"note,omitempty"`
}

// Approver is the approval callback, for example a bridge to a sec approval
// workflow or a staff confirmation screen.
type Approver func(ctx context.Context, req ApprovalRequest) (Approval, error)

// DefaultApprovalThreshold is the audience size above which a broadcast
// needs approval when Broadcasts.ApprovalThreshold is zero.
const DefaultApprovalThreshold = 100

// Broadcasts launches broadcasts and reports their delivery.
type Broadcasts struct {
	Contacts ContactStore
	Outbox   Outbox
	Access   Access
	Evidence EvidenceSink
	Approver Approver
	// ApprovalThreshold: audiences larger than this need the Approver.
	// Zero uses DefaultApprovalThreshold; negative requires approval always.
	// Agent-authored broadcasts always need approval.
	ApprovalThreshold int
	Now               func() time.Time
	NewID             func() string
}

// Audience returns the store's opted-in contacts matching tags. Opted-out
// and unknown-consent contacts are never included.
func (b *Broadcasts) Audience(ctx context.Context, storeID string, tags []string) ([]Contact, error) {
	all, err := b.Contacts.ListContacts(ctx, storeID)
	if err != nil {
		return nil, err
	}
	// Compare normalised numbers: an opt-out counts for every spelling of
	// the number, and nobody is messaged twice.
	skip := map[string]bool{}
	for i := range all {
		p, err := commerce.NormalizePhone(all[i].Phone)
		if err == nil && all[i].Consent == ConsentOptedOut {
			skip[p] = true
		}
		all[i].Phone = p
	}
	var out []Contact
	for _, c := range all {
		if c.StoreID != storeID || c.Consent != ConsentOptedIn || c.Phone == "" || skip[c.Phone] {
			continue
		}
		if len(tags) > 0 && !slices.ContainsFunc(c.Tags, func(t string) bool { return slices.Contains(tags, t) }) {
			continue
		}
		skip[c.Phone] = true
		out = append(out, c)
	}
	return out, nil
}

// Launch resolves the audience, obtains approval when required, records
// evidence and queues one outbox item per recipient.
func (b *Broadcasts) Launch(ctx context.Context, s Staff, bc Broadcast) (Broadcast, error) {
	if err := b.Access.Authorize(ctx, s, ActUpdate, bc.StoreID); err != nil {
		return bc, err
	}
	if bc.Sender == "" || bc.Template.Name == "" || bc.Template.Language == "" {
		return bc, &commerce.ValidationError{Fields: []commerce.FieldError{{Field: "template", Code: "required",
			Message: "sender and an approved template name and language are required"}}}
	}
	now := b.now()
	if bc.ID == "" {
		bc.ID = b.id()
	}
	bc.Author, bc.CreatedAt = s, now
	aud, err := b.Audience(ctx, bc.StoreID, bc.Tags)
	if err != nil {
		return bc, err
	}
	bc.Audience = len(aud)
	params := make([][]TemplateParam, len(aud))
	for i, c := range aud {
		if params[i], err = renderParams(bc, c); err != nil {
			return bc, err
		}
	}
	threshold := b.ApprovalThreshold
	if threshold == 0 {
		threshold = DefaultApprovalThreshold
	}
	if s.Agent || threshold < 0 || bc.Audience > threshold {
		if b.Approver == nil {
			return bc, ErrNeedsApproval
		}
		req := ApprovalRequest{BroadcastID: bc.ID, StoreID: bc.StoreID, Author: s, Template: bc.Template.Name,
			Audience: bc.Audience, Threshold: threshold}
		for _, p := range params[:min(3, len(params))] {
			var texts []string
			for _, tp := range p {
				texts = append(texts, tp.Text)
			}
			req.Sample = append(req.Sample, texts)
		}
		a, err := b.Approver(ctx, req)
		if err != nil {
			return bc, err
		}
		if !a.Approved || strings.TrimSpace(a.Approver) == "" || (s.Agent && a.Approver == s.ID) {
			return bc, ErrNotApproved
		}
		bc.ApprovedBy, bc.ApprovedAt = a.Approver, now
		if err := recordEvidence(ctx, b.Evidence, Evidence{Kind: EvidenceBroadcastApproved, StoreID: bc.StoreID, Actor: s,
			BroadcastID: bc.ID, Detail: map[string]string{"approver": a.Approver, "audience": strconv.Itoa(bc.Audience), "note": a.Note}}, now); err != nil {
			return bc, err
		}
	}
	if err := recordEvidence(ctx, b.Evidence, Evidence{Kind: EvidenceBroadcastLaunched, StoreID: bc.StoreID, Actor: s,
		BroadcastID: bc.ID, Detail: map[string]string{"template": bc.Template.Name, "audience": strconv.Itoa(bc.Audience),
			"automated": strconv.FormatBool(s.Agent)}}, now); err != nil {
		return bc, err
	}
	items := make([]Item, len(aud))
	for i, c := range aud {
		tm := bc.Template
		tm.To, tm.Body = c.Phone, params[i]
		items[i] = Item{ID: bc.StoreID + ":" + bc.ID + ":" + c.Phone, StoreID: bc.StoreID, Sender: bc.Sender, To: c.Phone, Template: &tm,
			BroadcastID: bc.ID, Automated: s.Agent, State: ItemQueued, NotBefore: now, CreatedAt: now, UpdatedAt: now}
	}
	return bc, b.Outbox.Enqueue(ctx, items...)
}

// Report returns the delivery report of a broadcast of storeID.
func (b *Broadcasts) Report(ctx context.Context, s Staff, storeID, broadcastID string) (DeliveryReport, error) {
	if err := b.Access.Authorize(ctx, s, ActRead, storeID); err != nil {
		return DeliveryReport{}, err
	}
	items, err := b.Outbox.List(ctx, ItemFilter{StoreID: storeID, BroadcastID: broadcastID})
	if err != nil {
		return DeliveryReport{}, err
	}
	if len(items) == 0 {
		return DeliveryReport{}, ErrNotFound
	}
	return Report(items), nil
}

// DeadLetters lists a store's dead-lettered items, optionally of one
// broadcast, with their reasons.
func DeadLetters(ctx context.Context, o Outbox, storeID, broadcastID string) ([]Item, error) {
	return o.List(ctx, ItemFilter{StoreID: storeID, BroadcastID: broadcastID, State: ItemDead})
}

func renderParams(bc Broadcast, c Contact) ([]TemplateParam, error) {
	vals := map[string]string{"buyer_name": c.Name, "buyer_first_name": firstName(c.Name), "buyer_phone": c.Phone}
	for k, v := range bc.Values {
		vals[k] = v
	}
	out := make([]TemplateParam, len(bc.Template.Body))
	for i, p := range bc.Template.Body {
		text, err := commerce.CompileTemplate(p.Text, commerce.ContextCustomer, commerce.ContextStore).
			Render(vals, commerce.RenderOptions{Unknown: commerce.FailOnUnknown})
		if err != nil {
			return nil, errors.Join(errors.New("whatsapp: broadcast parameter "+strconv.Itoa(i+1)), err)
		}
		out[i] = TemplateParam{Name: p.Name, Text: text}
	}
	return out, nil
}

func firstName(n string) string {
	if f := strings.Fields(n); len(f) > 0 {
		return f[0]
	}
	return ""
}

func (b *Broadcasts) now() time.Time {
	if b.Now != nil {
		return b.Now().UTC()
	}
	return time.Now().UTC()
}

func (b *Broadcasts) id() string {
	if b.NewID != nil {
		return b.NewID()
	}
	return newID()
}
