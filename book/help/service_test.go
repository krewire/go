package help_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krewire/krewire/book/help"
)

var (
	t0    = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	admin = help.Actor{ID: "root", Superadmin: true}
	staff = help.Actor{ID: "agent"}
)

func service(t *testing.T) (*help.Service, *help.MemoryStore, *time.Time) {
	t.Helper()
	now := t0
	st := &help.MemoryStore{}
	return &help.Service{Center: compile(t, content(), ""), Feedback: st, Comments: st, Lists: st,
		Limiter: &help.WindowLimiter{Limit: 2, Window: time.Hour}, Now: func() time.Time { return now }}, st, &now
}

func TestFeedbackRateLimitedPerVisitorAndVersioned(t *testing.T) {
	s, st, now := service(t)
	ctx := context.Background()
	a, _ := s.Center.Article("connect-doku")
	if err := s.SubmitFeedback(ctx, "v1", help.Feedback{Article: "connect-doku", Version: "0123456789ab", Helpful: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SubmitFeedback(ctx, "v1", help.Feedback{Article: "connect-doku", Version: "<bad>", Comment: " too short "}); err != nil {
		t.Fatal(err)
	}
	if err := s.SubmitFeedback(ctx, "v1", help.Feedback{Article: "refunds", Helpful: true}); !errors.Is(err, help.ErrRateLimited) ||
		help.HTTPStatus(err) != 429 {
		t.Fatalf("third answer in the window: %v", err)
	}
	if err := s.SubmitFeedback(ctx, "v2", help.Feedback{Article: "refunds", Helpful: true}); err != nil {
		t.Fatalf("another visitor is not limited: %v", err)
	}
	*now = now.Add(time.Hour)
	if err := s.SubmitFeedback(ctx, "v1", help.Feedback{Article: "refunds"}); err != nil {
		t.Fatalf("a new window allows again: %v", err)
	}
	fb, _ := st.ListFeedback(ctx)
	if len(fb) != 4 || fb[0].Article != "connect-doku" || fb[0].Version != "0123456789ab" || fb[1].Version != a.Version ||
		fb[1].Comment != "too short" || fb[0].Visitor != "v1" || !fb[0].At.Equal(t0) {
		t.Fatalf("stored feedback: %+v", fb)
	}
	if err := s.SubmitFeedback(ctx, "v3", help.Feedback{Article: "nope"}); help.HTTPStatus(err) != 404 {
		t.Fatalf("unknown article: %v", err)
	}
}

func TestCommentModeration(t *testing.T) {
	s, _, _ := service(t)
	ctx := context.Background()
	c, err := s.PostComment(ctx, "v1", help.Comment{Article: "refunds", Author: "Siti", Body: "<b>Thanks</b>",
		Status: help.CommentApproved})
	if err != nil || c.Status != help.CommentPending {
		t.Fatalf("new comments must be pending: %+v %v", c, err)
	}
	if got, _ := s.ApprovedComments(ctx, "refunds"); len(got) != 0 {
		t.Fatal("pending comment is public")
	}
	if err := s.Moderate(ctx, staff, c.ID, true); !errors.Is(err, help.ErrForbidden) || help.HTTPStatus(err) != 403 {
		t.Fatalf("non-superadmin moderated: %v", err)
	}
	if pending, _ := s.PendingComments(ctx, admin); len(pending) != 1 {
		t.Fatal("pending list")
	}
	if err := s.Moderate(ctx, admin, c.ID, true); err != nil {
		t.Fatal(err)
	}
	got, _ := s.ApprovedComments(ctx, "refunds")
	if len(got) != 1 || got[0].ModeratedBy != "root" || got[0].Body != "<b>Thanks</b>" {
		t.Fatalf("approved: %+v", got)
	}
	r, _ := s.PostComment(ctx, "v2", help.Comment{Article: "refunds", Author: "Spam", Body: "buy"})
	_ = s.Moderate(ctx, admin, r.ID, false)
	if got, _ = s.ApprovedComments(ctx, "refunds"); len(got) != 1 {
		t.Fatal("rejected comment is public")
	}
	if _, err := s.PostComment(ctx, "v3", help.Comment{Article: "refunds"}); help.HTTPStatus(err) != 422 {
		t.Fatalf("empty comment: %v", err)
	}
}

func TestSubscriptions(t *testing.T) {
	s, _, _ := service(t)
	ctx := context.Background()
	if err := s.Subscribe(ctx, "v1", "Siti@Example.com", "connect-doku", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Subscribe(ctx, "v2", "budi@example.com", "", "payments"); err != nil {
		t.Fatal(err)
	}
	_ = s.Subscribe(ctx, "v3", "siti@example.com", "", "payments")
	if err := s.Subscribe(ctx, "v4", "Siti <siti@example.com>", "refunds", ""); help.HTTPStatus(err) != 422 {
		t.Fatalf("display-name address: %v", err)
	}
	if err := s.Subscribe(ctx, "v4", "a@b.co", "", "nope"); help.HTTPStatus(err) != 404 {
		t.Fatalf("unknown category: %v", err)
	}
	got, err := s.Recipients(ctx, "connect-doku")
	if err != nil || strings.Join(got, ",") != "siti@example.com,budi@example.com" {
		t.Fatalf("recipients: %v %v", got, err)
	}
	if _, err := s.Subscribers(ctx, staff, help.ListName("category", "payments")); !errors.Is(err, help.ErrForbidden) {
		t.Fatal("subscriber list needs a superadmin")
	}
	if m, _ := s.Subscribers(ctx, admin, help.ListName("category", "payments")); len(m) != 2 {
		t.Fatalf("members: %v", m)
	}
}

// failingStore fails every write and read, as when the database is down.
type failingStore struct{ help.MemoryStore }

var errDown = errors.New("dial tcp 10.0.0.5:5432: connection refused")

func (*failingStore) AddFeedback(context.Context, help.Feedback) error { return errDown }
func (*failingStore) ListComments(context.Context, string, help.CommentStatus) ([]help.Comment, error) {
	return nil, errDown
}

func do(t *testing.T, h http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "203.0.113.9:5555"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestHandlerDegradesGracefully(t *testing.T) {
	s, _, _ := service(t)
	h := s.Handler(nil)
	if code, out := do(t, h, "GET", "/status", ""); code != 200 || out["feedback"] != true || out["comments"] != true {
		t.Fatalf("status: %d %v", code, out)
	}
	if code, _ := do(t, h, "POST", "/feedback", `{"article":"refunds","helpful":true}`); code != 200 {
		t.Fatalf("feedback: %d", code)
	}
	do(t, h, "POST", "/feedback", `{"article":"refunds","helpful":false}`)
	if code, _ := do(t, h, "POST", "/feedback", `{"article":"refunds","helpful":true}`); code != 429 {
		t.Fatalf("same IP over the limit: %d", code)
	}
	if code, out := do(t, h, "POST", "/comments", `{"article":"refunds","author":"A","body":"hi"}`); code != 200 ||
		out["status"] != "pending" {
		t.Fatalf("comment: %d %v", code, out)
	}
	if code, out := do(t, h, "GET", "/comments?article=refunds", ""); code != 200 || len(out["comments"].([]any)) != 0 {
		t.Fatalf("comments: %d %v", code, out)
	}
	if code, _ := do(t, h, "POST", "/feedback", `{`); code != 400 {
		t.Fatalf("bad JSON: %d", code)
	}

	// Stores down: 503 with no internal detail.
	down := &failingStore{}
	s2 := &help.Service{Center: s.Center, Feedback: down, Comments: down}
	h2 := s2.Handler(func(*http.Request) string { return "v" })
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/feedback", `{"article":"refunds","helpful":true}`},
		{"GET", "/comments?article=refunds", ""},
	} {
		code, out := do(t, h2, c.method, c.path, c.body)
		if code != 503 || out["error"] != "unavailable" {
			t.Fatalf("%s %s: %d %v", c.method, c.path, code, out)
		}
	}
	// Features not configured are reported off and answer 404.
	if code, out := do(t, h2, "GET", "/status", ""); code != 200 || out["subscriptions"] != false {
		t.Fatalf("status: %v", out)
	}
	if code, _ := do(t, h2, "POST", "/subscribe", `{"email":"a@b.co","article":"refunds"}`); code != 404 {
		t.Fatalf("disabled subscribe: %d", code)
	}
}

func TestMemorySourceSuperadminAuthoring(t *testing.T) {
	ctx := context.Background()
	src := &help.MemorySource{Now: func() time.Time { return t0 }}
	if err := src.PutCategory(staff, help.Category{Slug: "billing", Title: "Billing"}); !errors.Is(err, help.ErrForbidden) {
		t.Fatal("only superadmins author")
	}
	for i, slug := range []string{"billing", "setup"} {
		if err := src.PutCategory(admin, help.Category{Slug: slug, Title: strings.ToUpper(slug), Order: i}); err != nil {
			t.Fatal(err)
		}
	}
	bad := help.Document{Category: "billing", Slug: "invoices", Source: []byte("---\nvideo:\n  provider: youtube\n  id: nope\n---\n")}
	var be *help.BuildError
	if err := src.PutArticle(ctx, admin, bad); !errors.As(err, &be) || be.Line != 4 || be.File != "article:invoices" {
		t.Fatalf("invalid video must be refused on save: %v", err)
	}
	for _, d := range []help.Document{
		{Category: "billing", Slug: "invoices", Source: []byte("# Invoices\n")},
		{Category: "billing", Slug: "taxes", Source: []byte("# Taxes\n")},
		{Category: "setup", Slug: "2fa-setup", Source: []byte("---\ntags: [security]\n---\n# 2FA\n")},
	} {
		if err := src.PutArticle(ctx, admin, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := src.PutArticle(ctx, admin, help.Document{Category: "nope", Slug: "x"}); err == nil {
		t.Fatal("unknown category accepted")
	}
	if err := src.Reorder(admin, "billing", []string{"taxes", "invoices"}); err != nil {
		t.Fatal(err)
	}
	if err := src.Reorder(admin, "", []string{"setup", "billing"}); err != nil {
		t.Fatal(err)
	}
	c, err := help.Compile(ctx, src, help.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, a := range c.Articles() {
		order = append(order, a.Slug)
	}
	if strings.Join(order, ",") != "2fa-setup,taxes,invoices" {
		t.Fatalf("reordered: %v", order)
	}
	if a, _ := c.Article("taxes"); !a.UpdatedAt.Equal(t0) {
		t.Fatal("authoring time not recorded")
	}
	_ = src.DeleteArticle(admin, "taxes")
	if c, _ = help.Compile(ctx, src, help.Options{}); slices.ContainsFunc(c.Articles(), func(a *help.Article) bool {
		return a.Slug == "taxes"
	}) {
		t.Fatal("deleted article still compiled")
	}
}

// TestExportForAgents is the AI-native criterion: articles and their feedback
// export as structured data, so an agent can find low-rated articles and cite
// slugs.
func TestExportForAgents(t *testing.T) {
	s, _, now := service(t)
	s.Limiter = &help.WindowLimiter{Limit: 100, Window: time.Hour}
	ctx := context.Background()
	for i, helpful := range []bool{false, false, true, false} {
		*now = t0.Add(time.Duration(i) * time.Minute)
		_ = s.SubmitFeedback(ctx, "v", help.Feedback{Article: "refunds", Helpful: helpful, Comment: map[bool]string{false: "unclear"}[helpful]})
	}
	_ = s.SubmitFeedback(ctx, "v", help.Feedback{Article: "connect-doku", Helpful: true})
	c, _ := s.PostComment(ctx, "v", help.Comment{Article: "refunds", Author: "A", Body: "b"})
	_ = s.Moderate(ctx, admin, c.ID, true)
	data, err := s.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	low := data.LowRated(3, 5000)
	if len(low) != 1 || low[0].Slug != "refunds" || low[0].Feedback.HelpfulBPS != 2500 || low[0].Feedback.NotHelpful != 3 ||
		len(low[0].Feedback.Comments) != 3 || low[0].ApprovedComments != 1 || low[0].URL != "/payments/refunds" {
		t.Fatalf("low rated: %+v", low)
	}
	refunds := low[0]
	if v, ok := refunds.Feedback.ByVersion[refunds.Version]; !ok || v.Helpful+v.NotHelpful != 4 {
		t.Fatalf("feedback must be keyed by article version: %+v", refunds.Feedback.ByVersion)
	}
	b, _ := json.Marshal(data)
	for _, want := range []string{`"slug":"connect-doku"`, `"related":["custom-domain","refunds","dns"]`,
		`"video_url":"https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?start=30"`, `"markdown":"# Connect DOKU`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("export lacks %s", want)
		}
	}
	if strings.Contains(string(b), `"visitor"`) || strings.Contains(string(b), `"v"`) {
		t.Error("visitor keys must not be exported")
	}
}
