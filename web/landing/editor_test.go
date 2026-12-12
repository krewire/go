package landing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	human = Actor{ID: "owner@example.com"}
	agent = Actor{ID: "page-agent", Agent: true}
	bg    = context.Background()
)

func textPage(slug, title string, texts ...string) Page {
	p := Page{SchemaVersion: SchemaVersion, Slug: slug, Title: title}
	for i, s := range texts {
		p.Sections = append(p.Sections, Section{ID: fmt.Sprintf("t%d", i), Type: "text", Props: map[string]any{"text": s}})
	}
	return p
}

func newEditor(t *testing.T) (*Editor, *MemStore) {
	t.Helper()
	store := NewMemStore()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return NewEditor(EditorOptions{Store: store, Settings: store, Now: func() time.Time { return now }}), store
}

func mustCreate(t *testing.T, e *Editor, p Page) Record {
	t.Helper()
	rec, err := e.Create(bg, human, "acme", p)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestRevisionCapAndRestore(t *testing.T) {
	e, _ := newEditor(t)
	rec := mustCreate(t, e, textPage("sale", "v1", "save 1"))
	var err error
	for i := 2; i <= 21; i++ {
		rec, err = e.Save(bg, human, "acme", "sale", rec.Version, textPage("", fmt.Sprintf("v%d", i), fmt.Sprintf("save %d", i)))
		if err != nil {
			t.Fatal(err)
		}
	}
	hist, _ := e.History(bg, "acme", "sale")
	if len(hist) != DefaultMaxRevisions || hist[0].Number != 21 || hist[len(hist)-1].Number != 2 {
		t.Fatalf("after 21 saves: %d revisions, newest %d, oldest %d", len(hist), hist[0].Number, hist[len(hist)-1].Number)
	}
	rec, err = e.Restore(bg, human, "acme", "sale", rec.Version, 5)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Draft.Title != "v5" || rec.Head != 22 {
		t.Fatalf("restore: title %q head %d", rec.Draft.Title, rec.Head)
	}
	hist, _ = e.History(bg, "acme", "sale")
	if hist[0].Reason != ReasonRestore || hist[0].RestoredFrom != 5 || len(hist) != 20 {
		t.Fatalf("restore revision: %+v (%d kept)", hist[0], len(hist))
	}
	for _, n := range []int{5, 21} { // the restored and the newest older revision stay
		if _, err := e.o.Store.Revision(bg, "acme", "sale", n); err != nil {
			t.Errorf("revision %d gone after restore", n)
		}
	}
}

func TestRevisionCapIsConfigurable(t *testing.T) {
	store := NewMemStore()
	e := NewEditor(EditorOptions{Store: store, MaxRevisions: 3})
	rec, _ := e.Create(bg, human, "acme", textPage("x", "a"))
	for i := 0; i < 5; i++ {
		rec, _ = e.Save(bg, human, "acme", "x", rec.Version, textPage("", fmt.Sprint(i)))
	}
	if hist, _ := e.History(bg, "acme", "x"); len(hist) != 3 {
		t.Fatalf("kept %d revisions, want 3", len(hist))
	}
}

func TestRestoreOldSchemaRevision(t *testing.T) {
	e, store := newEditor(t)
	rec := mustCreate(t, e, textPage("old", "Current"))
	v1 := `{"title":"Legacy","slug":"old","sections":[{"type":"buttons","props":{"membersOnly":true,"items":[{"label":"Go","href":"https://example.com"}]}}]}`
	rec, err := store.Commit(bg, rec, rec.Version, []Revision{{Reason: ReasonSave, Data: json.RawMessage(v1)}}, 20)
	if err != nil {
		t.Fatal(err)
	}
	rec, err = e.Restore(bg, human, "acme", "old", rec.Version, rec.Head)
	if err != nil {
		t.Fatal(err)
	}
	s := rec.Draft.Sections[0]
	if rec.Draft.SchemaVersion != SchemaVersion || rec.Draft.Title != "Legacy" || s.Visibility.Login != "member" {
		t.Fatalf("migrated draft: %+v", rec.Draft)
	}
	item := s.Props["items"].([]any)[0].(map[string]any)
	if link, _ := item["link"].(map[string]any); link["url"] != "https://example.com" {
		t.Errorf("href not migrated to link: %v", item)
	}
}

func TestChangeSummary(t *testing.T) {
	e, _ := newEditor(t)
	rec := mustCreate(t, e, textPage("p", "Title", "a", "b"))
	next := textPage("", "New title", "a changed")
	next.Sections = append(next.Sections, Section{ID: "faq", Type: "spacer"})
	if _, err := e.Save(bg, agent, "acme", "p", rec.Version, next); err != nil {
		t.Fatal(err)
	}
	hist, _ := e.History(bg, "acme", "p")
	c := hist[0].Changes
	if strings.Join(c.Added, ",") != "faq (spacer)" || strings.Join(c.Removed, ",") != "t1 (text)" ||
		strings.Join(c.Modified, ",") != "t0 (text)" || strings.Join(c.Settings, ",") != "title" {
		t.Fatalf("changes = %+v", c)
	}
	if !strings.Contains(c.Summary, "added 1 section(s): faq (spacer)") || !hist[0].Actor.Agent {
		t.Errorf("summary %q actor %+v", c.Summary, hist[0].Actor)
	}
}

func TestUpdateIgnoresFieldsOutsideAllowList(t *testing.T) {
	e, _ := newEditor(t)
	rec := mustCreate(t, e, textPage("p", "Title", "x"))
	patch := map[string]json.RawMessage{
		"title":             json.RawMessage(`"Patched"`),
		"seo":               json.RawMessage(`{"noindex":true}`),
		"slug":              json.RawMessage(`"hijack"`),
		"schemaVersion":     json.RawMessage(`1`),
		"published":         json.RawMessage(`{"title":"evil"}`),
		"publishedRevision": json.RawMessage(`99`),
		"version":           json.RawMessage(`1000`),
		"isAdmin":           json.RawMessage(`true`),
	}
	rec, ignored, err := e.Update(bg, human, "acme", "p", rec.Version, patch)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ignored, ",") != "isAdmin,published,publishedRevision,schemaVersion,slug,version" {
		t.Errorf("ignored = %v", ignored)
	}
	if rec.Draft.Title != "Patched" || !rec.Draft.SEO.NoIndex || rec.Slug != "p" || rec.Draft.Slug != "p" ||
		rec.Published != nil || rec.Version != 2 || rec.Draft.SchemaVersion != SchemaVersion {
		t.Fatalf("record after update: %+v", rec)
	}
}

func TestOptimisticConcurrency(t *testing.T) {
	e, _ := newEditor(t)
	rec := mustCreate(t, e, textPage("p", "T"))
	if _, err := e.Save(bg, human, "acme", "p", rec.Version+1, textPage("", "stale")); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version: %v", err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := e.Save(bg, human, "acme", "p", rec.Version, textPage("", fmt.Sprint(i))); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			} else if !errors.Is(err, ErrConflict) {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("%d concurrent saves of version %d succeeded, want 1", ok, rec.Version)
	}
	if _, err := e.Create(bg, human, "acme", textPage("p", "dup")); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate create: %v", err)
	}
}

func TestPublishWorkflowAndAgentPolicy(t *testing.T) {
	e, store := newEditor(t)
	rec, err := e.Create(bg, agent, "acme", textPage("index", "Agent draft", "hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Page(bg, "acme", "index"); !errors.Is(err, ErrNotFound) {
		t.Fatal("draft is public")
	}
	if _, err := e.Publish(bg, agent, "acme", "index", rec.Version); !errors.Is(err, ErrHumanRequired) {
		t.Fatalf("agent publish: %v", err)
	}
	if rec, err = e.Publish(bg, human, "acme", "index", rec.Version); err != nil || rec.PublishedRevision != rec.Head {
		t.Fatalf("publish: %v %+v", err, rec)
	}
	rec, _ = e.Save(bg, human, "acme", "index", rec.Version, textPage("", "Edited draft"))
	if p, _ := e.Page(bg, "acme", "index"); p.Title != "Agent draft" {
		t.Errorf("public page changed by a draft save: %q", p.Title)
	}
	if slugs, _ := e.Published(bg, "acme"); strings.Join(slugs, ",") != "index" {
		t.Errorf("published = %v", slugs)
	}
	if _, err := e.Unpublish(bg, agent, "acme", "index", rec.Version); !errors.Is(err, ErrHumanRequired) {
		t.Errorf("agent unpublish: %v", err)
	}
	store.SetStoreSettings("acme", StoreSettings{AgentsMayPublish: true})
	if rec, err = e.Publish(bg, agent, "acme", "index", rec.Version); err != nil {
		t.Fatalf("agent publish with policy: %v", err)
	}
	if rec, err = e.Unpublish(bg, human, "acme", "index", rec.Version); err != nil || rec.Published != nil {
		t.Fatalf("unpublish: %v", err)
	}
	if _, err := e.Page(bg, "acme", "index"); !errors.Is(err, ErrNotFound) {
		t.Error("unpublished page still public")
	}
}

func TestExportImportAndReset(t *testing.T) {
	e, _ := newEditor(t)
	src := textPage("promo", "Promo", "one")
	src.SEO = SEO{Title: "Promo SEO"}
	rec := mustCreate(t, e, src)
	file, err := e.Export(bg, "acme", "promo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), `"format": "krewire.landing-page"`) || !strings.Contains(string(file), `"formatVersion": 1`) {
		t.Fatalf("export envelope: %s", file)
	}
	// Import into another store and slug creates the page.
	other, _ := newEditor(t)
	got, err := other.Import(bg, human, "beta", "copy", 0, file)
	if err != nil || got.Draft.SEO.Title != "Promo SEO" || got.Slug != "copy" || got.Draft.Slug != "copy" {
		t.Fatalf("import new: %v %+v", err, got.Draft)
	}

	// An invalid file is rejected with structured errors and changes nothing.
	bad := strings.Replace(string(file), `"type": "text"`, `"type": "marquee"`, 1)
	bad = strings.Replace(bad, `"title": "Promo"`, `"title": ""`, 1)
	_, err = e.Import(bg, human, "acme", "promo", rec.Version, []byte(bad))
	var ve *ValidationError
	if !errors.As(err, &ve) || !hasRule(ve.Errors, "/page/title", "required") || !hasRule(ve.Errors, "/page/sections/0/type", "unknown_type") {
		t.Fatalf("invalid import: %v", err)
	}
	for _, f := range []string{`{"format":"other","formatVersion":1,"page":{}}`, `{"format":"krewire.landing-page","formatVersion":9,"page":{}}`, `[`} {
		if _, err := e.Import(bg, human, "acme", "promo", rec.Version, []byte(f)); !errors.As(err, &ve) {
			t.Errorf("%s accepted: %v", f, err)
		}
	}
	if hist, _ := e.History(bg, "acme", "promo"); len(hist) != 1 {
		t.Fatalf("rejected imports wrote %d revisions", len(hist)-1)
	}

	// A valid import snapshots the current draft first, then imports.
	v1 := `{"format":"krewire.landing-page","formatVersion":1,"page":{"title":"From v1","sections":[{"type":"text","props":{"text":"hi","visibleOn":"mobile"}}]}}`
	rec, err = e.Import(bg, human, "acme", "promo", rec.Version, []byte(v1))
	if err != nil || rec.Draft.Title != "From v1" || rec.Draft.Sections[0].Visibility.Device != "mobile" {
		t.Fatalf("import v1: %v %+v", err, rec.Draft)
	}
	hist, _ := e.History(bg, "acme", "promo")
	if hist[0].Reason != ReasonImport || hist[1].Reason != ReasonBackup {
		t.Fatalf("import history: %s, %s", hist[0].Reason, hist[1].Reason)
	}
	if bp, _ := Decode(hist[1].Data); bp.Title != "Promo" {
		t.Errorf("backup holds %q", bp.Title)
	}

	rec, err = e.Reset(bg, human, "acme", "promo", rec.Version, textPage("tpl", "Template", "starter"))
	if err != nil || rec.Draft.Title != "Template" || rec.Slug != "promo" {
		t.Fatalf("reset: %v", err)
	}
	hist, _ = e.History(bg, "acme", "promo")
	if hist[0].Reason != ReasonReset || hist[1].Reason != ReasonBackup {
		t.Errorf("reset history: %s, %s", hist[0].Reason, hist[1].Reason)
	}
}

func TestStoreDefaultsFeedRenderer(t *testing.T) {
	e, store := newEditor(t)
	store.SetStoreSettings("acme", StoreSettings{Theme: Theme{Width: "wide", Font: "serif"}})
	rec := mustCreate(t, e, textPage("index", "Home", "x"))
	e.Publish(bg, human, "acme", "index", rec.Version)
	r := mustRenderer(t)
	h := r.Handler(HandlerOptions{Store: e, Tenant: func(*http.Request) (string, error) { return "acme", nil }})
	body := serve(t, h, "/", "", "").Body.String()
	if !strings.Contains(body, `class="kiw-landing kiw-pw-wide kiw-font-serif"`) {
		t.Errorf("store theme not applied: %.300s", body)
	}
}

func TestSEOMetaTags(t *testing.T) {
	p := textPage("p", "Page title", "x")
	p.Description = "Plain description"
	p.SEO = SEO{Title: "SEO <title>", Canonical: "https://shop.example/p", OGImage: "/og.png", NoIndex: true}
	out := render(t, mustRenderer(t), Request{}, p)
	for _, want := range []string{
		`<title>SEO &lt;title&gt;</title>`,
		`<meta name="description" content="Plain description">`,
		`<meta name="robots" content="noindex">`,
		`<link rel="canonical" href="https://shop.example/p">`,
		`<meta property="og:title" content="SEO &lt;title&gt;">`,
		`<meta property="og:image" content="/og.png">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	p.SEO = SEO{}
	if out := render(t, mustRenderer(t), Request{}, p); strings.Contains(out, "robots") || strings.Contains(out, "og:") {
		t.Error("indexable page without SEO emits robots or og tags")
	}
	p.SEO = SEO{Canonical: "javascript:alert(1)", OGImage: "data:image/png;base64,x"}
	clean, errs := Validate(p)
	if clean.SEO.Canonical != "" || clean.SEO.OGImage != "" || !hasRule(errs, "/seo/canonical", "unsafe_url") {
		t.Errorf("unsafe SEO URLs kept: %+v %v", clean.SEO, errs)
	}
}
