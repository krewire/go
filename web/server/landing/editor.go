package landing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Revision reasons.
const (
	ReasonSave    = "save"
	ReasonRestore = "restore"
	ReasonImport  = "import"
	ReasonReset   = "reset"
	// ReasonBackup marks the snapshot of the current draft taken before an
	// import or reset overwrites it.
	ReasonBackup = "backup"
)

// DefaultMaxRevisions is how many revisions a page keeps by default.
const DefaultMaxRevisions = 20

// Actor is who makes a change. Agent marks an AI agent: its edits are saved
// as drafts and need a human to publish, unless the store allows it.
type Actor struct {
	ID    string `json:"id"`
	Agent bool   `json:"agent,omitempty"`
}

// Revision is an immutable snapshot of a page draft.
type Revision struct {
	// Number increases per page and is never reused.
	Number  int       `json:"number"`
	Created time.Time `json:"created"`
	Actor   Actor     `json:"actor"`
	Reason  string    `json:"reason"`
	// RestoredFrom is the revision a restore copied.
	RestoredFrom int `json:"restoredFrom,omitempty"`
	// Changes summarises the difference to the previous draft.
	Changes Changes `json:"changes"`
	// Data is the page JSON as saved, at the schema version of that time;
	// Restore migrates it with Decode.
	Data json.RawMessage `json:"data"`
}

// Record is the editable state of one page.
type Record struct {
	Tenant string `json:"tenant"`
	Slug   string `json:"slug"`
	Draft  Page   `json:"draft"`
	// Version is the optimistic concurrency token: every write must name
	// the version it read and fails with ErrConflict when it moved on.
	Version int64 `json:"version"`
	// Head is the number of the newest revision.
	Head int `json:"head"`
	// Published is what the public sees; nil means unpublished. It is a
	// copy, so trimming old revisions never breaks the live page.
	Published         *Page     `json:"published,omitempty"`
	PublishedRevision int       `json:"publishedRevision,omitempty"`
	Updated           time.Time `json:"updated"`
}

// RevisionStore reads the revision history of a page, newest first.
type RevisionStore interface {
	Revisions(ctx context.Context, tenant, slug string) ([]Revision, error)
	// Revision returns one revision, or ErrNotFound.
	Revision(ctx context.Context, tenant, slug string, number int) (Revision, error)
}

// EditStore is the write path of page storage. Implementations live outside
// web (orm, cloud); MemStore is the in-memory reference.
type EditStore interface {
	RevisionStore
	// Load returns the record of a page, or ErrNotFound.
	Load(ctx context.Context, tenant, slug string) (Record, error)
	// Records lists the records of a tenant, sorted by slug.
	Records(ctx context.Context, tenant string) ([]Record, error)
	// Commit atomically stores rec if the stored version equals expect
	// (0: the page must not exist yet), sets its Version to expect+1,
	// appends revs in order with the next numbers, sets Head and drops
	// the oldest revisions beyond keep. It returns ErrConflict on a
	// version mismatch.
	Commit(ctx context.Context, rec Record, expect int64, revs []Revision, keep int) (Record, error)
}

// Editor errors.
var (
	ErrConflict      = errors.New("landing: page was changed by someone else; reload and retry")
	ErrExists        = errors.New("landing: page already exists")
	ErrHumanRequired = errors.New("landing: publishing an agent's edit needs a human (or the store's agent publish policy)")
)

// ValidationError rejects a page that fails validation. Errors are the
// structured problems (path, rule, message) an agent can repair.
type ValidationError struct{ Errors Errors }

func (e *ValidationError) Error() string { return "landing: invalid page: " + e.Errors.Error() }

// EditorOptions configures an Editor.
type EditorOptions struct {
	Store EditStore
	// Registry defaults to DefaultRegistry.
	Registry *Registry
	// Settings supplies store defaults and the agent publish policy.
	Settings SettingsSource
	// MaxRevisions defaults to DefaultMaxRevisions.
	MaxRevisions int
	// Now defaults to time.Now.
	Now func() time.Time
}

// Editor is the editing side of landing pages: drafts, revisions, publish,
// export, import and reset. It also implements PageStore (published pages
// only), DraftStore and ThemeProvider for the renderer.
type Editor struct{ o EditorOptions }

// NewEditor returns an Editor.
func NewEditor(o EditorOptions) *Editor {
	if o.Registry == nil {
		o.Registry = DefaultRegistry()
	}
	if o.MaxRevisions <= 0 {
		o.MaxRevisions = DefaultMaxRevisions
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Editor{o: o}
}

// warningRules do not block a save; every other validation error does.
var warningRules = map[string]bool{"heading_order": true}

// Check validates p strictly: it returns the cleaned page, or a
// *ValidationError listing the blocking problems.
func (e *Editor) Check(p Page) (Page, error) {
	clean, errs := e.o.Registry.Validate(p)
	var blocking Errors
	for _, er := range errs {
		if !warningRules[er.Rule] {
			blocking = append(blocking, er)
		}
	}
	if len(blocking) > 0 {
		return Page{}, &ValidationError{Errors: blocking}
	}
	return clean, nil
}

// Create stores a new draft page with its first revision.
func (e *Editor) Create(ctx context.Context, a Actor, tenant string, p Page) (Record, error) {
	if !slugRe.MatchString(p.Slug) {
		return Record{}, &ValidationError{Errors: Errors{{Path: "/slug", Rule: "invalid_slug", Message: "slug must match " + slugRe.String()}}}
	}
	if _, err := e.o.Store.Load(ctx, tenant, p.Slug); err == nil {
		return Record{}, ErrExists
	} else if !errors.Is(err, ErrNotFound) {
		return Record{}, err
	}
	return e.commit(ctx, a, Record{Tenant: tenant, Slug: p.Slug}, 0, p, ReasonSave, 0, false)
}

// Save replaces the draft with p. The slug and schema version are kept;
// the public page does not change until Publish.
func (e *Editor) Save(ctx context.Context, a Actor, tenant, slug string, version int64, p Page) (Record, error) {
	rec, err := e.load(ctx, tenant, slug, version)
	if err != nil {
		return Record{}, err
	}
	return e.commit(ctx, a, rec, version, p, ReasonSave, 0, false)
}

// Update applies the allow-listed fields of patch (UpdatableFields) to the
// draft and saves it. It returns the names of the fields it ignored.
func (e *Editor) Update(ctx context.Context, a Actor, tenant, slug string, version int64, patch map[string]json.RawMessage) (Record, []string, error) {
	rec, err := e.load(ctx, tenant, slug, version)
	if err != nil {
		return Record{}, nil, err
	}
	b, err := json.Marshal(rec.Draft)
	if err != nil {
		return Record{}, nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		return Record{}, nil, err
	}
	allowed := UpdatableFields()
	var ignored []string
	for k, v := range patch {
		if slices.Contains(allowed, k) {
			doc[k] = v
		} else {
			ignored = append(ignored, k)
		}
	}
	slices.Sort(ignored)
	b, err = json.Marshal(doc)
	if err != nil {
		return Record{}, nil, err
	}
	var p Page
	if err := json.Unmarshal(b, &p); err != nil {
		return Record{}, nil, &ValidationError{Errors: Errors{{Path: "", Rule: "type", Message: err.Error()}}}
	}
	rec, err = e.commit(ctx, a, rec, version, p, ReasonSave, 0, false)
	return rec, ignored, err
}

// Restore copies revision number into the draft as a new revision; the
// rest of the history stays. Revisions of older schema versions are
// migrated by Decode.
func (e *Editor) Restore(ctx context.Context, a Actor, tenant, slug string, version int64, number int) (Record, error) {
	rec, err := e.load(ctx, tenant, slug, version)
	if err != nil {
		return Record{}, err
	}
	rev, err := e.o.Store.Revision(ctx, tenant, slug, number)
	if err != nil {
		return Record{}, err
	}
	p, err := Decode(rev.Data)
	if err != nil {
		return Record{}, err
	}
	return e.commit(ctx, a, rec, version, p, ReasonRestore, number, false)
}

// Publish points the public page at the current draft (the head revision).
func (e *Editor) Publish(ctx context.Context, a Actor, tenant, slug string, version int64) (Record, error) {
	if err := e.mayPublish(ctx, a, tenant); err != nil {
		return Record{}, err
	}
	rec, err := e.load(ctx, tenant, slug, version)
	if err != nil {
		return Record{}, err
	}
	pub := clonePage(rec.Draft)
	rec.Published, rec.PublishedRevision, rec.Updated = &pub, rec.Head, e.o.Now()
	return e.o.Store.Commit(ctx, rec, version, nil, e.o.MaxRevisions)
}

// Unpublish takes the page off the public site; the draft stays.
func (e *Editor) Unpublish(ctx context.Context, a Actor, tenant, slug string, version int64) (Record, error) {
	if err := e.mayPublish(ctx, a, tenant); err != nil {
		return Record{}, err
	}
	rec, err := e.load(ctx, tenant, slug, version)
	if err != nil {
		return Record{}, err
	}
	rec.Published, rec.PublishedRevision, rec.Updated = nil, 0, e.o.Now()
	return e.o.Store.Commit(ctx, rec, version, nil, e.o.MaxRevisions)
}

func (e *Editor) mayPublish(ctx context.Context, a Actor, tenant string) error {
	if !a.Agent {
		return nil
	}
	s, err := e.storeSettings(ctx, tenant)
	if err != nil {
		return err
	}
	if !s.AgentsMayPublish {
		return ErrHumanRequired
	}
	return nil
}

// History returns the revisions of a page, newest first.
func (e *Editor) History(ctx context.Context, tenant, slug string) ([]Revision, error) {
	return e.o.Store.Revisions(ctx, tenant, slug)
}

func (e *Editor) load(ctx context.Context, tenant, slug string, version int64) (Record, error) {
	rec, err := e.o.Store.Load(ctx, tenant, slug)
	if err != nil {
		return Record{}, err
	}
	if rec.Version != version {
		return Record{}, ErrConflict
	}
	return rec, nil
}

// commit validates p as the new draft of rec and stores it with a revision.
// With backup, the current draft is snapshotted first.
func (e *Editor) commit(ctx context.Context, a Actor, rec Record, version int64, p Page, reason string, from int, backup bool) (Record, error) {
	p.SchemaVersion, p.Slug = SchemaVersion, rec.Slug
	clean, err := e.Check(p)
	if err != nil {
		return Record{}, err
	}
	now := e.o.Now()
	var revs []Revision
	if backup {
		b, err := json.Marshal(rec.Draft)
		if err != nil {
			return Record{}, err
		}
		revs = append(revs, Revision{Created: now, Actor: a, Reason: ReasonBackup, Changes: Changes{Summary: "snapshot before " + reason}, Data: b})
	}
	data, err := json.Marshal(clean)
	if err != nil {
		return Record{}, err
	}
	prev := rec.Draft
	if version == 0 {
		prev = Page{}
	}
	revs = append(revs, Revision{Created: now, Actor: a, Reason: reason, RestoredFrom: from, Changes: Diff(prev, clean), Data: data})
	rec.Draft, rec.Updated = clean, now
	return e.o.Store.Commit(ctx, rec, version, revs, e.o.MaxRevisions)
}

func (e *Editor) storeSettings(ctx context.Context, tenant string) (StoreSettings, error) {
	if e.o.Settings == nil {
		return StoreSettings{}, nil
	}
	return e.o.Settings.StoreSettings(ctx, tenant)
}

// Page implements PageStore: it returns the published page only, so drafts
// are never served publicly.
func (e *Editor) Page(ctx context.Context, tenant, slug string) (Page, error) {
	rec, err := e.o.Store.Load(ctx, tenant, slug)
	if err != nil {
		return Page{}, err
	}
	if rec.Published == nil {
		return Page{}, ErrNotFound
	}
	return clonePage(*rec.Published), nil
}

// Published implements PageStore.
func (e *Editor) Published(ctx context.Context, tenant string) ([]string, error) {
	recs, err := e.o.Store.Records(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range recs {
		if r.Published != nil {
			out = append(out, r.Slug)
		}
	}
	return out, nil
}

// Draft implements DraftStore for signed previews.
func (e *Editor) Draft(ctx context.Context, tenant, slug string) (Page, error) {
	rec, err := e.o.Store.Load(ctx, tenant, slug)
	if err != nil {
		return Page{}, err
	}
	return clonePage(rec.Draft), nil
}

// Theme implements ThemeProvider with the store default.
func (e *Editor) Theme(ctx context.Context, tenant string) (Theme, error) {
	s, err := e.storeSettings(ctx, tenant)
	return s.Theme, err
}

// StoreSettings implements SettingsSource.
func (e *Editor) StoreSettings(ctx context.Context, tenant string) (StoreSettings, error) {
	return e.storeSettings(ctx, tenant)
}

func clonePage(p Page) Page {
	b, err := json.Marshal(p)
	if err != nil {
		panic(fmt.Sprintf("landing: clone page: %v", err))
	}
	var out Page
	if err := json.Unmarshal(b, &out); err != nil {
		panic(fmt.Sprintf("landing: clone page: %v", err))
	}
	return out
}
