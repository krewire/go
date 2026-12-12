# `book`

Import: `github.com/krewire/krewire/book`

## Purpose

Assembles an ordered Markdown content tree into a book-shaped website: chapter
pages, sidebar navigation, a table of contents, prev/next links, a client-side
search index, and a versioned stylesheet. It is the engine behind the `book`
workload kind and the `docs/` output of `krewire.com`.

The package depends only on `markdown` and the standard library — never on
`web` or `web/ssg` — so a book can be adopted progressively alongside a
site without pulling in the HTTP framework.

## Main API

- `book.Load(input, title, author string) (*Book, error)`: Loads a content
  directory into ordered chapters.
- `book.LoadWithRules(input, title, author, base string, include, exclude []string) (*Book, error)`: Loads with glob-based content selection.
- `book.Build(cfg Config) ([]string, error)`: Renders the content to a static
  site and returns the created paths, sorted for determinism.
- `book.Serve(b *Book, addr string) error` / `book.ServeConfig(cfg Config, addr string) error`:
  Serve a loaded book over HTTP.
- `book.LiveHandler(cfg Config) http.Handler`: Serves the book and rebuilds on
  request for local development.
- `(*Book).BuildSearchIndex() SearchIndex` / `(*Book).BuildNavManifest() NavManifest`:
  Generate the search and navigation payloads embedded in the output.
- `book.ParseFrontmatter(raw, v)`, `book.FrontmatterLine(raw, path...)`,
  `book.ContentName(name)`, `book.MarkdownTitle(body, fallback)`: the
  frontmatter and naming rules, shared with companion packages.
- `book.LoadConfigFile(path string) (*Config, error)` / `book.FindConfigFile(dir string) string`:
  Read `book.yaml`, `book.yml`, or the compatible subset of zero-configuration conventions.

`Config` controls `Title`, `Author`, `Input`, `Output`, `BasePath`, `MountPath`
(place the book under `/docs/` in a shared output), `NoRootTOC`, `Include` /
`Exclude` globs, `NavLinks`, `FooterText`, `Version`, `Theme`, `ExtraCSS`, and
`ExtraJS`.

## Example

<!-- docs:compile id=book-example -->
```go
package main

import (
	"log"

	"github.com/krewire/krewire/book"
)

func main() {
	b, err := book.Load("content", "Krewire Guide", "Krewire Contributors")
	if err != nil {
		log.Fatal(err)
	}

	if _, err := book.Build(book.Config{
		Title:  b.Title,
		Author: b.Author,
		Input:  "content",
		Output: ".krewire/build",
	}); err != nil {
		log.Fatal(err)
	}
}
```

## Help center (`book/help`)

Import: `github.com/krewire/krewire/book/help`. A companion package that turns
the same content conventions into a help center or small learning site:
categories contain ordered articles, each with an optional video, a body,
related articles and, when an application serves the API, "was this helpful?"
feedback, moderated comments and subscriptions.

- **Content** (`Source`): `FSSource{FS}` reads one directory per category
  (`10-payments/`, optional `_index.md` with `title`, `description`, `order`)
  holding one Markdown file per article; numeric prefixes order both, as in
  `book`. `MemorySource` is the reference for an admin-managed database:
  `PutCategory`, `PutArticle`, `DeleteArticle` and `Reorder` take an
  `Actor` and require `Superadmin` (`ErrForbidden`), and articles are
  validated on save.
- **Frontmatter**: `title`, `category`, `order`, `summary`, `tags`,
  `related` (slugs), `lang`, and `video: {provider: youtube, id: <11 chars>,
  start: <seconds>}`.
- **Compile** (`Compile(ctx, src, Options{Lang, Base, MaxRelated})`): renders
  Markdown with `markdown.RenderSafeWithBase`, so raw `<iframe>`, `<script>`
  and event handlers are stripped. Errors are `*BuildError` (`ErrBuild`)
  formatted `file:line: field: message` for an invalid video, an unknown
  category or related slug, or a duplicate slug. Each article gets a
  `Version` (source fingerprint).
- **Videos**: never raw HTML. The template renders the validated `video`
  field as exactly one `<iframe>` from the fixed allow-list
  (`EmbedOrigins()`: `https://www.youtube-nocookie.com/embed/<id>`, YouTube's
  privacy-enhanced mode per https://support.google.com/youtube/answer/171780;
  the 11-character ID pattern is observed, verify against provider docs),
  lazy-loaded, sandboxed, with a strict referrer policy and a
  `frame-src` CSP limited to the allow-list.
- **Related articles**: the explicit `related` list first, then articles
  sharing the most tags (reading order breaks ties); an article never lists
  itself.
- **Static site** (`Pages`/`Build(center, dir, SiteOptions{Title, Base, API,
  Strings})`): `index.html`, `<category>/index.html`,
  `<category>/<article>.html` (extensionless URLs, like `book`), `help.css`
  (book's reader CSS plus help widgets) and `help.json`. With an empty `API`
  no widget or script is emitted. With `API` set, the widgets ship `hidden`
  and `help.js` reveals them only after `GET {API}/status` answers; any
  failure leaves the article readable and shows a short notice. Server text is
  inserted with `textContent`. Labels come from `UIStrings` (`en`, `id`)
  by the center's `Lang`.
- **Dynamic features** (`Service{Center, Feedback, Comments, Lists, Limiter}`;
  each store optional, nil disables the feature): `SubmitFeedback` (helpful
  yes/no, optional comment, stored with slug and the version the page carried,
  rate-limited per visitor by `Limiter`, default `WindowLimiter{10, 1h}`),
  `PostComment` (always `pending`), `ApprovedComments`, `PendingComments` and
  `Moderate` (superadmin), `Subscribe` to an article or category list
  (`ListName`; `SubscriberLists` is the slice of the #846 mail lists the
  help center needs), `Subscribers` (superadmin) and `Recipients(article)` for
  update notices. `Handler(visitor)` serves `GET /status`, `POST /feedback`,
  `GET|POST /comments` and `POST /subscribe`; store failures answer 503
  `{"error":"unavailable"}` without internal detail (`HTTPStatus`).
  `VisitorKey` hashes a client identifier so raw IPs are not stored.
- **Export for agents**: `Export(center, feedback, comments)` /
  `Service.Export(ctx)` return `ExportData` — articles with Markdown, URL,
  version, tags, related slugs, video URL, and `FeedbackStats` (counts,
  integer `HelpfulBPS`, per-version counts, feedback notes; visitor keys are
  never exported). `ExportData.LowRated(minVotes, maxHelpfulBPS)` lists the
  articles to rewrite first.

`book/help` imports only the standard library, `book` and `markdown`.
Course enrolment, quizzes, certificates and video hosting are out of scope.

## Design boundary

- **Progressive companion:** `MountPath` and `NoRootTOC` let a book share one
  output directory with an `ssg` site, so a landing page can own `/` while the
  content lives under `/docs/`.
- **Deterministic output:** chapters are ordered by frontmatter `order`/`weight`
  then slug; `Build` returns sorted paths so repeated builds are reproducible.
- **Downward only:** imports `markdown` and `config`; never imports
  `krew` or `web`. `book/help` adds no dependency of its own (guarded by
  `book/help/dependency_test.go`).
