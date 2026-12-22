# `book` — Markdown Content Compiler

`github.com/krewire/krewire/book` assembles an ordered Markdown content tree
into a book-shaped static website: chapter pages, sidebar navigation, a table of
contents, previous/next links, a client-side search index, and a versioned
stylesheet.

It is the engine behind the `book` workload kind and depends only on
`markdown`, `config`, and the standard library — never on `web` or
`web/ssg`.

## Quick start

```go
b, err := book.Load("content", "Krewire Handbook", "Krewire Contributors")
if err != nil {
	return err
}

_, err = book.Build(book.Config{
	Title:  b.Title,
	Author: b.Author,
	Input:  "content",
	Output: ".krewire/build",
})
```

## Layout

- `chapter.go` — chapter model
- `load.go` — content loading and frontmatter
- `naming.go` — ordering, slugs, and titles
- `links.go` — base-path link prefixing
- `pages.go` — page-tree rendering
- `build.go` — export orchestration
- `serve.go` — HTTP serving
- `search.go` — client search index
- `theme.go` — light/dark theming
- `frontmatter.go` — frontmatter parsing, line lookup and content naming shared with companions
- `help/` — help center companion: categories, articles, safe video embeds, feedback, comments, subscriptions

## Documentation

- [Package reference](../../docs/modules/book.md)
- [Book workload guide](../../docs/workloads/book.md)
