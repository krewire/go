// Package help builds a help center (a small learning site) on top of book:
// categories contain ordered articles, each with an optional video, a body,
// related articles and, when an application serves the API, "was this
// helpful?" feedback, moderated comments and subscriptions.
//
// Content comes from a Source: FSSource reads a directory tree (the default,
// file-based like book), MemorySource is the reference for content managed in
// an admin screen by superadmins. Compile validates and renders it; Pages and
// Build emit a static site that works with no API at all. Service holds the
// dynamic features behind interfaces and degrades gracefully: the static
// pages keep working when its API is unavailable.
//
// Article Markdown is rendered with markdown.RenderSafeWithBase, so raw
// <iframe>, <script> and event handlers are stripped. Videos are never raw
// HTML: the structured `video` frontmatter field is validated and rendered by
// the template as one privacy-enhanced embed from a fixed allow-list.
package help

import (
	"errors"
	"fmt"
	"html/template"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// videoProvider is one allow-listed embed origin.
type videoProvider struct {
	origin string
	path   string
	id     *regexp.Regexp
}

// videoProviders is the fixed allow-list. YouTube's privacy-enhanced mode
// serves embeds from https://www.youtube-nocookie.com/embed/<id>
// (https://support.google.com/youtube/answer/171780). The 11-character ID
// pattern is YouTube's observed format; verify against provider docs.
var videoProviders = map[string]videoProvider{
	"youtube": {origin: "https://www.youtube-nocookie.com", path: "/embed/",
		id: regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)},
}

// maxVideoStart bounds the start offset (24 hours).
const maxVideoStart = 86400

// EmbedOrigins returns the allow-listed embed origins, sorted.
func EmbedOrigins() []string {
	var out []string
	for _, p := range videoProviders {
		out = append(out, p.origin)
	}
	sort.Strings(out)
	return out
}

// Video is an article's structured video: a provider name and the video's
// ID, never a URL or iframe. Start is an optional offset in seconds.
type Video struct {
	Provider string `yaml:"provider" json:"provider"`
	ID       string `yaml:"id" json:"id"`
	Start    int    `yaml:"start,omitempty" json:"start,omitempty"`
}

// Validate checks the provider against the allow-list and the ID format. The
// field name of the first problem ("provider", "id" or "start") is returned
// with the error.
func (v Video) Validate() (field string, err error) {
	p, ok := videoProviders[v.Provider]
	switch {
	case !ok:
		return "provider", fmt.Errorf("video provider %q is not allowed (allowed: youtube)", v.Provider)
	case !p.id.MatchString(v.ID):
		return "id", fmt.Errorf("invalid %s video ID %q", v.Provider, v.ID)
	case v.Start < 0 || v.Start > maxVideoStart:
		return "start", fmt.Errorf("video start must be 0-%d seconds", maxVideoStart)
	}
	return "", nil
}

// EmbedURL returns the privacy-enhanced embed URL of a valid video.
func (v Video) EmbedURL() (string, error) {
	if _, err := v.Validate(); err != nil {
		return "", err
	}
	p := videoProviders[v.Provider]
	u := p.origin + p.path + v.ID
	if v.Start > 0 {
		u += "?start=" + strconv.Itoa(v.Start)
	}
	return u, nil
}

// Category groups ordered articles.
type Category struct {
	Slug        string     `json:"slug"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	Order       int        `json:"order"`
	Articles    []*Article `json:"-"`
}

// Article is one compiled help article. Version fingerprints its source, so
// feedback can be tied to the text the visitor read.
type Article struct {
	Slug      string    `json:"slug"`
	Category  string    `json:"category"`
	Title     string    `json:"title"`
	Summary   string    `json:"summary,omitempty"`
	Order     int       `json:"order"`
	Tags      []string  `json:"tags,omitempty"`
	Related   []string  `json:"related,omitempty"`
	Video     *Video    `json:"video,omitempty"`
	Lang      string    `json:"lang,omitempty"`
	File      string    `json:"file"`
	Version   string    `json:"version"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
	Markdown  string    `json:"markdown"`
	// Body is the sanitised HTML of Markdown (no video; the template adds it).
	Body template.HTML `json:"-"`
	// RelatedArticles is resolved by Compile: the explicit Related list, then
	// articles sharing tags; never the article itself.
	RelatedArticles []*Article `json:"-"`
}

// Center is a compiled help center.
type Center struct {
	Lang       string
	Categories []*Category
	articles   map[string]*Article
}

// Article returns the article with slug.
func (c *Center) Article(slug string) (*Article, bool) {
	a, ok := c.articles[slug]
	return a, ok
}

// Articles returns every article in reading order.
func (c *Center) Articles() []*Article {
	var out []*Article
	for _, cat := range c.Categories {
		out = append(out, cat.Articles...)
	}
	return out
}

// ErrBuild classifies content that cannot be compiled.
var ErrBuild = errors.New("help: invalid content")

// BuildError locates a content problem: "file:line: field: message".
type BuildError struct {
	File  string `json:"file"`
	Line  int    `json:"line,omitempty"`
	Field string `json:"field,omitempty"`
	Msg   string `json:"message"`
}

func (e *BuildError) Error() string {
	loc := e.File
	if e.Line > 0 {
		loc += ":" + strconv.Itoa(e.Line)
	}
	if e.Field != "" {
		loc += ": " + e.Field
	}
	return loc + ": " + e.Msg
}

// Is makes errors.Is(err, ErrBuild) true.
func (e *BuildError) Is(target error) bool { return target == ErrBuild }
