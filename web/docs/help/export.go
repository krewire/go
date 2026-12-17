package help

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"
)

// VoteCount is helpful / not-helpful answers. HelpfulBPS is the helpful
// share in basis points (0-10000; integer, no floats).
type VoteCount struct {
	Helpful    int `json:"helpful"`
	NotHelpful int `json:"not_helpful"`
	HelpfulBPS int `json:"helpful_bps"`
}

func (v *VoteCount) add(helpful bool) {
	if helpful {
		v.Helpful++
	} else {
		v.NotHelpful++
	}
	v.HelpfulBPS = v.Helpful * 10000 / (v.Helpful + v.NotHelpful)
}

// FeedbackStats summarises an article's feedback; ByVersion separates
// answers given to older texts. Comments are the optional feedback notes.
type FeedbackStats struct {
	VoteCount
	ByVersion map[string]VoteCount `json:"by_version,omitempty"`
	Comments  []string             `json:"comments,omitempty"`
}

// ArticleExport is one article as structured data for agents.
type ArticleExport struct {
	Slug      string         `json:"slug"`
	Category  string         `json:"category"`
	Title     string         `json:"title"`
	Summary   string         `json:"summary,omitempty"`
	URL       string         `json:"url"`
	Lang      string         `json:"lang"`
	Version   string         `json:"version"`
	UpdatedAt time.Time      `json:"updated_at,omitzero"`
	Tags      []string       `json:"tags,omitempty"`
	Related   []string       `json:"related,omitempty"`
	Video     *Video         `json:"video,omitempty"`
	VideoURL  string         `json:"video_url,omitempty"`
	Markdown  string         `json:"markdown"`
	Feedback  *FeedbackStats `json:"feedback,omitempty"`
	// ApprovedComments counts public comments.
	ApprovedComments int `json:"approved_comments,omitempty"`
}

// ExportData is the whole help center as structured data: articles with
// their Markdown, related slugs and, when given, feedback. Agents use it to
// find low-rated articles, draft rewrites and answer support questions
// citing article slugs.
type ExportData struct {
	Lang       string          `json:"lang"`
	Categories []Category      `json:"categories"`
	Articles   []ArticleExport `json:"articles"`
}

// Export builds ExportData from a center, its feedback and comments (both
// optional; visitor keys are never exported).
func Export(c *Center, feedback []Feedback, comments []Comment) ExportData {
	out := ExportData{Lang: c.Lang, Categories: []Category{}, Articles: []ArticleExport{}}
	for _, cat := range c.Categories {
		cp := *cat
		cp.Articles = nil
		out.Categories = append(out.Categories, cp)
	}
	stats := map[string]*FeedbackStats{}
	for _, f := range feedback {
		st := stats[f.Article]
		if st == nil {
			st = &FeedbackStats{ByVersion: map[string]VoteCount{}}
			stats[f.Article] = st
		}
		st.add(f.Helpful)
		v := st.ByVersion[f.Version]
		v.add(f.Helpful)
		st.ByVersion[f.Version] = v
		if f.Comment != "" {
			st.Comments = append(st.Comments, f.Comment)
		}
	}
	approved := map[string]int{}
	for _, cm := range comments {
		if cm.Status == CommentApproved {
			approved[cm.Article]++
		}
	}
	for _, a := range c.Articles() {
		e := ArticleExport{Slug: a.Slug, Category: a.Category, Title: a.Title, Summary: a.Summary,
			URL: "/" + a.Category + "/" + a.Slug, Lang: a.Lang, Version: a.Version, UpdatedAt: a.UpdatedAt,
			Tags: a.Tags, Video: a.Video, Markdown: a.Markdown, Feedback: stats[a.Slug],
			ApprovedComments: approved[a.Slug]}
		if a.Video != nil {
			e.VideoURL, _ = a.Video.EmbedURL()
		}
		for _, r := range a.RelatedArticles {
			e.Related = append(e.Related, r.Slug)
		}
		out.Articles = append(out.Articles, e)
	}
	return out
}

// LowRated returns articles with at least minVotes answers whose helpful
// share is at most maxHelpfulBPS, worst first.
func (e ExportData) LowRated(minVotes, maxHelpfulBPS int) []ArticleExport {
	var out []ArticleExport
	for _, a := range e.Articles {
		if f := a.Feedback; f != nil && f.Helpful+f.NotHelpful >= minVotes && f.HelpfulBPS <= maxHelpfulBPS {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Feedback.HelpfulBPS < out[j].Feedback.HelpfulBPS })
	return out
}

// Export returns the center with all stored feedback and comments.
func (s *Service) Export(ctx context.Context) (ExportData, error) {
	var fb []Feedback
	var cs []Comment
	var err error
	if s.Feedback != nil {
		if fb, err = s.Feedback.ListFeedback(ctx); err != nil {
			return ExportData{}, unavailable(err)
		}
	}
	if s.Comments != nil {
		if cs, err = s.Comments.ListComments(ctx, "", ""); err != nil {
			return ExportData{}, unavailable(err)
		}
	}
	return Export(s.Center, fb, cs), nil
}

// MemoryStore is an in-memory FeedbackStore, CommentStore and
// SubscriberLists for tests and single-process sites.
type MemoryStore struct {
	mu       sync.Mutex
	feedback []Feedback
	comments []Comment
	lists    map[string][]string
}

// AddFeedback appends f.
func (m *MemoryStore) AddFeedback(_ context.Context, f Feedback) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.feedback = append(m.feedback, f)
	return nil
}

// ListFeedback returns all feedback.
func (m *MemoryStore) ListFeedback(context.Context) ([]Feedback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.feedback), nil
}

// AddComment appends c.
func (m *MemoryStore) AddComment(_ context.Context, c Comment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.comments = append(m.comments, c)
	return nil
}

// ListComments filters by article and status ("" matches all).
func (m *MemoryStore) ListComments(_ context.Context, article string, status CommentStatus) ([]Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Comment
	for _, c := range m.comments {
		if (article == "" || c.Article == article) && (status == "" || c.Status == status) {
			out = append(out, c)
		}
	}
	return out, nil
}

// SetCommentStatus moderates a comment.
func (m *MemoryStore) SetCommentStatus(_ context.Context, id string, status CommentStatus, by string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.comments {
		if m.comments[i].ID == id {
			m.comments[i].Status, m.comments[i].ModeratedBy, m.comments[i].ModeratedAt = status, by, at
			return nil
		}
	}
	return invalid("unknown comment " + id)
}

// Subscribe adds email to list once.
func (m *MemoryStore) Subscribe(_ context.Context, list, email string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lists == nil {
		m.lists = map[string][]string{}
	}
	if !slices.Contains(m.lists[list], email) {
		m.lists[list] = append(m.lists[list], email)
	}
	return nil
}

// Members returns list's emails.
func (m *MemoryStore) Members(_ context.Context, list string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.lists[list]), nil
}
