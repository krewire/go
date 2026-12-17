package help

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Feedback is one "was this helpful?" answer, stored with the article slug
// and the version the visitor read. Visitor is an opaque key, never exported.
type Feedback struct {
	Article string    `json:"article"`
	Version string    `json:"version"`
	Helpful bool      `json:"helpful"`
	Comment string    `json:"comment,omitempty"`
	Visitor string    `json:"-"`
	At      time.Time `json:"at"`
}

// FeedbackStore persists feedback.
type FeedbackStore interface {
	AddFeedback(ctx context.Context, f Feedback) error
	ListFeedback(ctx context.Context) ([]Feedback, error)
}

// CommentStatus is a comment's moderation state.
type CommentStatus string

const (
	CommentPending  CommentStatus = "pending"
	CommentApproved CommentStatus = "approved"
	CommentRejected CommentStatus = "rejected"
)

// Comment is a visitor comment; only approved comments are public.
type Comment struct {
	ID          string        `json:"id"`
	Article     string        `json:"article"`
	Author      string        `json:"author"`
	Body        string        `json:"body"`
	Status      CommentStatus `json:"status"`
	Visitor     string        `json:"-"`
	At          time.Time     `json:"at"`
	ModeratedBy string        `json:"moderated_by,omitempty"`
	ModeratedAt time.Time     `json:"moderated_at,omitzero"`
}

// CommentStore persists comments. ListComments with an empty status lists
// every comment of the article ("" article: every article).
type CommentStore interface {
	AddComment(ctx context.Context, c Comment) error
	ListComments(ctx context.Context, article string, status CommentStatus) ([]Comment, error)
	SetCommentStatus(ctx context.Context, id string, status CommentStatus, by string, at time.Time) error
}

// SubscriberLists is the part of a mailing-list store (the mail lists of
// #846) the help center needs. List names come from ListName.
type SubscriberLists interface {
	Subscribe(ctx context.Context, list, email string) error
	Members(ctx context.Context, list string) ([]string, error)
}

// ListName returns the subscriber list of a category or an article
// ("help:category:<slug>", "help:article:<slug>").
func ListName(kind, slug string) string { return "help:" + kind + ":" + slug }

// Limiter decides whether key may act at now.
type Limiter interface {
	Allow(key string, now time.Time) bool
}

// WindowLimiter allows Limit actions per key in each fixed Window.
type WindowLimiter struct {
	Limit  int
	Window time.Duration

	mu   sync.Mutex
	hits map[string]windowCount
}

type windowCount struct {
	start time.Time
	n     int
}

// Allow counts one action for key.
func (l *WindowLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string]windowCount{}
	}
	w := l.hits[key]
	if now.Sub(w.start) >= l.Window {
		for k, v := range l.hits { // prune expired windows
			if now.Sub(v.start) >= l.Window {
				delete(l.hits, k)
			}
		}
		w = windowCount{start: now}
	}
	if w.n >= l.Limit {
		return false
	}
	w.n++
	l.hits[key] = w
	return true
}

// Service errors. HTTPStatus maps them.
var (
	ErrUnknownArticle = errors.New("help: unknown article")
	ErrInvalidInput   = errors.New("help: invalid input")
	ErrRateLimited    = errors.New("help: too many requests")
	ErrDisabled       = errors.New("help: feature not enabled")
	// ErrUnavailable wraps a store failure so the API answers 503 and the
	// static page keeps working.
	ErrUnavailable = errors.New("help: temporarily unavailable")
)

func invalid(msg string) error { return errors.Join(ErrInvalidInput, errors.New(msg)) }

func unavailable(err error) error {
	if err == nil {
		return nil
	}
	return errors.Join(ErrUnavailable, err)
}

// Service serves the dynamic features of a compiled Center. Each store is
// optional: a nil store disables its feature. Limiter defaults to 10 actions
// per visitor per hour for each of feedback, comments and subscriptions.
type Service struct {
	Center    *Center
	Feedback  FeedbackStore
	Comments  CommentStore
	Lists     SubscriberLists
	Limiter   Limiter
	Now       func() time.Time
	initLimit sync.Once
}

var versionRe = regexp.MustCompile(`^[0-9a-f]{12}$`)

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) allow(kind, visitor string) error {
	s.initLimit.Do(func() {
		if s.Limiter == nil {
			s.Limiter = &WindowLimiter{Limit: 10, Window: time.Hour}
		}
	})
	if visitor == "" {
		return invalid("visitor key is required")
	}
	if !s.Limiter.Allow(kind+":"+visitor, s.now()) {
		return ErrRateLimited
	}
	return nil
}

func (s *Service) article(slug string) (*Article, error) {
	if s.Center == nil {
		return nil, ErrUnknownArticle
	}
	a, ok := s.Center.Article(slug)
	if !ok {
		return nil, ErrUnknownArticle
	}
	return a, nil
}

// SubmitFeedback records a helpful yes/no with an optional comment. The
// version is the one the visitor's page carried, or the current one.
func (s *Service) SubmitFeedback(ctx context.Context, visitor string, f Feedback) error {
	if s.Feedback == nil {
		return ErrDisabled
	}
	a, err := s.article(f.Article)
	if err != nil {
		return err
	}
	f.Comment = strings.TrimSpace(f.Comment)
	if utf8.RuneCountInString(f.Comment) > 1000 {
		return invalid("comment is longer than 1000 characters")
	}
	if !versionRe.MatchString(f.Version) {
		f.Version = a.Version
	}
	if err := s.allow("feedback", visitor); err != nil {
		return err
	}
	f.Visitor, f.At = visitor, s.now()
	return unavailable(s.Feedback.AddFeedback(ctx, f))
}

// PostComment stores a comment as pending moderation.
func (s *Service) PostComment(ctx context.Context, visitor string, c Comment) (Comment, error) {
	if s.Comments == nil {
		return Comment{}, ErrDisabled
	}
	if _, err := s.article(c.Article); err != nil {
		return Comment{}, err
	}
	c.Author, c.Body = strings.TrimSpace(c.Author), strings.TrimSpace(c.Body)
	if c.Author == "" || utf8.RuneCountInString(c.Author) > 80 || c.Body == "" || utf8.RuneCountInString(c.Body) > 2000 {
		return Comment{}, invalid("author (1-80) and body (1-2000 characters) are required")
	}
	if err := s.allow("comment", visitor); err != nil {
		return Comment{}, err
	}
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return Comment{}, err
	}
	c.ID, c.Status, c.Visitor, c.At = "C-"+hex.EncodeToString(id), CommentPending, visitor, s.now()
	c.ModeratedBy, c.ModeratedAt = "", time.Time{}
	return c, unavailable(s.Comments.AddComment(ctx, c))
}

// ApprovedComments lists the public comments of an article.
func (s *Service) ApprovedComments(ctx context.Context, article string) ([]Comment, error) {
	if s.Comments == nil {
		return nil, ErrDisabled
	}
	if _, err := s.article(article); err != nil {
		return nil, err
	}
	cs, err := s.Comments.ListComments(ctx, article, CommentApproved)
	return cs, unavailable(err)
}

// PendingComments lists comments awaiting moderation (superadmin).
func (s *Service) PendingComments(ctx context.Context, actor Actor) ([]Comment, error) {
	if err := actor.check(); err != nil {
		return nil, err
	}
	if s.Comments == nil {
		return nil, ErrDisabled
	}
	cs, err := s.Comments.ListComments(ctx, "", CommentPending)
	return cs, unavailable(err)
}

// Moderate approves or rejects a comment (superadmin).
func (s *Service) Moderate(ctx context.Context, actor Actor, id string, approve bool) error {
	if err := actor.check(); err != nil {
		return err
	}
	if s.Comments == nil {
		return ErrDisabled
	}
	st := CommentRejected
	if approve {
		st = CommentApproved
	}
	return s.Comments.SetCommentStatus(ctx, id, st, actor.ID, s.now())
}

// Subscribe adds email to the article's list, or to a category's list when
// article is empty.
func (s *Service) Subscribe(ctx context.Context, visitor, email, article, category string) error {
	if s.Lists == nil {
		return ErrDisabled
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(email))
	if err != nil || addr.Name != "" {
		return invalid("a plain email address is required")
	}
	list := ""
	switch {
	case article != "":
		if _, err := s.article(article); err != nil {
			return err
		}
		list = ListName("article", article)
	case s.Center != nil && slices.ContainsFunc(s.Center.Categories, func(c *Category) bool { return c.Slug == category }):
		list = ListName("category", category)
	default:
		return ErrUnknownArticle
	}
	if err := s.allow("subscribe", visitor); err != nil {
		return err
	}
	return unavailable(s.Lists.Subscribe(ctx, list, strings.ToLower(addr.Address)))
}

// Subscribers lists a list's members (superadmin).
func (s *Service) Subscribers(ctx context.Context, actor Actor, list string) ([]string, error) {
	if err := actor.check(); err != nil {
		return nil, err
	}
	if s.Lists == nil {
		return nil, ErrDisabled
	}
	m, err := s.Lists.Members(ctx, list)
	return m, unavailable(err)
}

// Recipients returns who to notify when an article changes: its own and its
// category's subscribers, without duplicates. Sending is the mail module's job.
func (s *Service) Recipients(ctx context.Context, article string) ([]string, error) {
	if s.Lists == nil {
		return nil, ErrDisabled
	}
	a, err := s.article(article)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range []string{ListName("article", a.Slug), ListName("category", a.Category)} {
		m, err := s.Lists.Members(ctx, l)
		if err != nil {
			return nil, unavailable(err)
		}
		for _, e := range m {
			if !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// VisitorKey derives an opaque visitor key (for rate limits) from a client
// identifier such as an IP address or a cookie, so the raw value is not stored.
func VisitorKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:12])
}
