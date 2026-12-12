package help

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"slices"
	"sort"
	"strings"

	"github.com/krewire/krewire/book"
	"github.com/krewire/krewire/markdown"
)

// DefaultMaxRelated bounds the related list of an article.
const DefaultMaxRelated = 5

// Options configures Compile.
type Options struct {
	// Lang is the default BCP-47 language of articles ("en", "id"); an
	// article's `lang` frontmatter overrides it. Default "en".
	Lang string
	// Base is the URL prefix the site is served under, e.g. "/help/".
	Base string
	// MaxRelated bounds related articles; default DefaultMaxRelated.
	MaxRelated int
}

type articleMeta struct {
	Title    string   `yaml:"title"`
	Category string   `yaml:"category"`
	Summary  string   `yaml:"summary"`
	Lang     string   `yaml:"lang"`
	Order    *int     `yaml:"order"`
	Tags     []string `yaml:"tags"`
	Related  []string `yaml:"related"`
	Video    *Video   `yaml:"video"`
}

// parseDocument reads frontmatter and validates the video, returning errors
// located at the offending file line.
func parseDocument(d Document) (*Article, error) {
	var m articleMeta
	body, err := book.ParseFrontmatter(d.Source, &m)
	if err != nil {
		return nil, &BuildError{File: d.Path, Line: 1, Msg: err.Error()}
	}
	if m.Video != nil {
		if field, err := m.Video.Validate(); err != nil {
			return nil, &BuildError{File: d.Path, Line: book.FrontmatterLine(d.Source, "video", field),
				Field: "video." + field, Msg: err.Error()}
		}
	}
	a := &Article{Slug: d.Slug, Category: cmpOr(m.Category, d.Category), Summary: strings.TrimSpace(m.Summary),
		Order: d.Order, Video: m.Video, Lang: m.Lang, File: d.Path, UpdatedAt: d.UpdatedAt, Markdown: string(body),
		Title: cmpOr(m.Title, book.MarkdownTitle(body, d.Slug))}
	if m.Order != nil {
		a.Order = *m.Order
	}
	for _, t := range m.Tags {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" && !slices.Contains(a.Tags, t) {
			a.Tags = append(a.Tags, t)
		}
	}
	a.Related = m.Related
	sum := sha256.Sum256(d.Source)
	a.Version = hex.EncodeToString(sum[:6])
	return a, nil
}

// Compile validates and renders a Source. Build errors (*BuildError, matching
// ErrBuild) name the file and line: an invalid video, an unknown category or
// related slug, or a duplicate slug.
func Compile(ctx context.Context, src Source, opts Options) (*Center, error) {
	content, err := src.Content(ctx)
	if err != nil {
		return nil, err
	}
	lang := cmpOr(opts.Lang, "en")
	c := &Center{Lang: lang, articles: map[string]*Article{}}
	cats := map[string]*Category{}
	for _, cat := range content.Categories {
		cp := cat
		cp.Articles = nil
		cats[cat.Slug] = &cp
		c.Categories = append(c.Categories, &cp)
	}
	sort.SliceStable(c.Categories, func(i, j int) bool {
		a, b := c.Categories[i], c.Categories[j]
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		return a.Slug < b.Slug
	})
	for _, d := range content.Documents {
		a, err := parseDocument(d)
		if err != nil {
			return nil, err
		}
		cat, ok := cats[a.Category]
		if !ok {
			return nil, &BuildError{File: d.Path, Line: book.FrontmatterLine(d.Source, "category"), Field: "category",
				Msg: "unknown category " + a.Category}
		}
		if prev, dup := c.articles[a.Slug]; dup {
			return nil, &BuildError{File: d.Path, Field: "slug", Msg: "slug " + a.Slug + " is also used by " + prev.File}
		}
		a.Lang = cmpOr(a.Lang, lang)
		html, err := markdown.RenderSafeWithBase([]byte(a.Markdown), cmpOr(opts.Base, "/"))
		if err != nil {
			return nil, &BuildError{File: d.Path, Msg: err.Error()}
		}
		a.Body = template.HTML(html) // sanitised: raw iframes and scripts are gone
		c.articles[a.Slug] = a
		cat.Articles = append(cat.Articles, a)
	}
	for _, cat := range c.Categories {
		sort.SliceStable(cat.Articles, func(i, j int) bool {
			a, b := cat.Articles[i], cat.Articles[j]
			if a.Order != b.Order {
				return a.Order < b.Order
			}
			return a.Slug < b.Slug
		})
	}
	max := opts.MaxRelated
	if max <= 0 {
		max = DefaultMaxRelated
	}
	byFile := map[string][]byte{}
	for _, d := range content.Documents {
		byFile[d.Path] = d.Source
	}
	for _, a := range c.Articles() {
		if err := c.relate(a, max, byFile[a.File]); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// relate resolves the explicit related list, then fills with articles that
// share the most tags (ties in reading order). An article never lists itself.
func (c *Center) relate(a *Article, max int, src []byte) error {
	seen := map[string]bool{a.Slug: true}
	for _, s := range a.Related {
		r, ok := c.articles[s]
		if !ok {
			return &BuildError{File: a.File, Line: book.FrontmatterLine(src, "related"), Field: "related",
				Msg: "unknown related article " + s}
		}
		if !seen[s] && len(a.RelatedArticles) < max {
			seen[s] = true
			a.RelatedArticles = append(a.RelatedArticles, r)
		}
	}
	type cand struct {
		a      *Article
		shared int
		pos    int
	}
	var cands []cand
	for i, o := range c.Articles() {
		if seen[o.Slug] {
			continue
		}
		n := 0
		for _, t := range o.Tags {
			if slices.Contains(a.Tags, t) {
				n++
			}
		}
		if n > 0 {
			cands = append(cands, cand{o, n, i})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].shared != cands[j].shared {
			return cands[i].shared > cands[j].shared
		}
		return cands[i].pos < cands[j].pos
	})
	for _, k := range cands {
		if len(a.RelatedArticles) == max {
			break
		}
		a.RelatedArticles = append(a.RelatedArticles, k.a)
	}
	return nil
}
