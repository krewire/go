package help

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/book"
)

// Document is one raw article: Markdown with optional YAML frontmatter.
// Path names it in build errors; Category and Slug default from the path.
type Document struct {
	Path      string    `json:"path"`
	Category  string    `json:"category"`
	Slug      string    `json:"slug"`
	Order     int       `json:"order"`
	Source    []byte    `json:"source"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

// Content is everything a Source holds.
type Content struct {
	Categories []Category `json:"categories"`
	Documents  []Document `json:"documents"`
}

// Source supplies help content. FSSource (files) is the default;
// MemorySource is the reference for an admin-managed database.
type Source interface {
	Content(ctx context.Context) (Content, error)
}

// FSSource reads a book-style tree: one directory per category (ordered by
// numeric prefix, with an optional _index.md or index.md giving title,
// description and order) holding one Markdown file per article.
type FSSource struct {
	FS fs.FS
}

type categoryMeta struct {
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Order       *int   `yaml:"order"`
}

// Content walks the tree. Files at the root are ignored: every article
// belongs to a category.
func (s FSSource) Content(_ context.Context) (Content, error) {
	var c Content
	dirs, err := fs.ReadDir(s.FS, ".")
	if err != nil {
		return c, err
	}
	for _, d := range dirs {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		slug, order, _ := book.ContentName(d.Name())
		cat := Category{Slug: slug, Title: slug, Order: order}
		files, err := fs.ReadDir(s.FS, d.Name())
		if err != nil {
			return c, err
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".md") {
				continue
			}
			p := path.Join(d.Name(), f.Name())
			raw, err := fs.ReadFile(s.FS, p)
			if err != nil {
				return c, err
			}
			if f.Name() == "_index.md" || f.Name() == "index.md" {
				var m categoryMeta
				body, err := book.ParseFrontmatter(raw, &m)
				if err != nil {
					return c, &BuildError{File: p, Msg: err.Error()}
				}
				cat.Title = cmpOr(m.Title, book.MarkdownTitle(body, slug))
				cat.Description = m.Description
				if m.Order != nil {
					cat.Order = *m.Order
				}
				continue
			}
			aslug, aorder, _ := book.ContentName(f.Name())
			var mod time.Time
			if info, err := f.Info(); err == nil {
				mod = info.ModTime().UTC()
			}
			c.Documents = append(c.Documents, Document{Path: p, Category: slug, Slug: aslug, Order: aorder,
				Source: raw, UpdatedAt: mod})
		}
		c.Categories = append(c.Categories, cat)
	}
	return c, nil
}

func cmpOr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// Actor is who performs an admin action. Only superadmins (#849) author
// content, moderate comments and read subscriber lists.
type Actor struct {
	ID         string
	Superadmin bool
}

// ErrForbidden is returned when a non-superadmin attempts an admin action.
var ErrForbidden = errors.New("help: superadmin required")

func (a Actor) check() error {
	if !a.Superadmin || a.ID == "" {
		return ErrForbidden
	}
	return nil
}

// MemorySource is an in-memory, admin-managed Source: superadmins create and
// order categories and articles. A database-backed store implements the same
// methods. Articles are validated on save, so a bad video ID is refused
// before it reaches a build.
type MemorySource struct {
	mu         sync.Mutex
	categories map[string]Category
	docs       map[string]Document
	Now        func() time.Time
}

// Content returns a snapshot.
func (m *MemorySource) Content(_ context.Context) (Content, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var c Content
	for _, cat := range m.categories {
		c.Categories = append(c.Categories, cat)
	}
	for _, d := range m.docs {
		d.Source = slices.Clone(d.Source)
		c.Documents = append(c.Documents, d)
	}
	sort.Slice(c.Documents, func(i, j int) bool { return c.Documents[i].Slug < c.Documents[j].Slug })
	return c, nil
}

// PutCategory creates or updates a category.
func (m *MemorySource) PutCategory(actor Actor, c Category) error {
	if err := actor.check(); err != nil {
		return err
	}
	if !validSlug.MatchString(c.Slug) {
		return &BuildError{File: "category:" + c.Slug, Field: "slug", Msg: "must be a lower-case slug"}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.categories == nil {
		m.categories = map[string]Category{}
	}
	c.Articles = nil
	m.categories[c.Slug] = c
	return nil
}

// PutArticle validates and stores an article in an existing category.
func (m *MemorySource) PutArticle(ctx context.Context, actor Actor, d Document) error {
	if err := actor.check(); err != nil {
		return err
	}
	if d.Path == "" {
		d.Path = "article:" + d.Slug
	}
	if !validSlug.MatchString(d.Slug) {
		return &BuildError{File: d.Path, Field: "slug", Msg: "must be a lower-case slug"}
	}
	if _, err := parseDocument(d); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.categories[d.Category]; !ok {
		return &BuildError{File: d.Path, Field: "category", Msg: "unknown category " + d.Category}
	}
	if m.docs == nil {
		m.docs = map[string]Document{}
	}
	d.UpdatedAt = m.now()
	d.Source = slices.Clone(d.Source)
	m.docs[d.Slug] = d
	return nil
}

// DeleteArticle removes an article.
func (m *MemorySource) DeleteArticle(actor Actor, slug string) error {
	if err := actor.check(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.docs, slug)
	return nil
}

// Reorder sets the order of categories (category == "") or of the articles
// of one category to the order of slugs; unlisted items keep theirs.
func (m *MemorySource) Reorder(actor Actor, category string, slugs []string) error {
	if err := actor.check(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range slugs {
		if category == "" {
			if c, ok := m.categories[s]; ok {
				c.Order = (i + 1) * 10
				m.categories[s] = c
			}
		} else if d, ok := m.docs[s]; ok && d.Category == category {
			d.Order = (i + 1) * 10
			m.docs[s] = d
		}
	}
	return nil
}

func (m *MemorySource) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// validSlug is a lower-case URL slug.
var validSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
