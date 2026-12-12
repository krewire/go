package help

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/krewire/krewire/book"
)

//go:embed templates
var files embed.FS

var pageTmpl = template.Must(template.ParseFS(files, "templates/page.tmpl"))

// helpCSS extends book's reader stylesheet with the help-center widgets.
const helpCSS = `
.help-video{position:relative;aspect-ratio:16/9;margin:1rem 0}
.help-video iframe{position:absolute;inset:0;width:100%;height:100%;border:0}
.help-related ul,.help-article-list,.help-categories{list-style:none;padding-left:0}
.help-card{display:block;padding:1rem;border:1px solid var(--border,#ddd);border-radius:.5rem;text-decoration:none}
.help-feedback,.help-comments,.help-subscribe{margin-top:2rem}
`

// Strings are the UI labels of one language.
type Strings struct {
	Categories      string `json:"-"`
	Related         string `json:"-"`
	Helpful         string `json:"-"`
	Yes             string `json:"-"`
	No              string `json:"-"`
	FeedbackComment string `json:"-"`
	Comments        string `json:"-"`
	Name            string `json:"-"`
	PostComment     string `json:"-"`
	Subscribe       string `json:"-"`
	Unavailable     string `json:"unavailable"`
	Thanks          string `json:"thanks"`
	Pending         string `json:"pending"`
	Subscribed      string `json:"subscribed"`
	Limited         string `json:"limited"`
}

// UIStrings holds the built-in English and Indonesian labels; other
// languages fall back to English unless SiteOptions.Strings is set.
var UIStrings = map[string]Strings{
	"en": {Categories: "Help center", Related: "Related articles", Helpful: "Was this article helpful?", Yes: "Yes",
		No: "No", FeedbackComment: "What was missing? (optional) Press No again to send.", Comments: "Comments",
		Name: "Your name", PostComment: "Post comment", Subscribe: "Get updates",
		Unavailable: "Feedback and comments are unavailable right now.", Thanks: "Thank you for your feedback.",
		Pending: "Thanks! Your comment will appear after moderation.", Subscribed: "Subscribed.",
		Limited: "Too many requests. Please try again later."},
	"id": {Categories: "Pusat bantuan", Related: "Artikel terkait", Helpful: "Apakah artikel ini membantu?", Yes: "Ya",
		No: "Tidak", FeedbackComment: "Apa yang kurang? (opsional) Tekan Tidak lagi untuk mengirim.", Comments: "Komentar",
		Name: "Nama Anda", PostComment: "Kirim komentar", Subscribe: "Dapatkan pembaruan",
		Unavailable: "Masukan dan komentar sedang tidak tersedia.", Thanks: "Terima kasih atas masukan Anda.",
		Pending: "Terima kasih! Komentar Anda tampil setelah dimoderasi.", Subscribed: "Berlangganan.",
		Limited: "Terlalu banyak permintaan. Coba lagi nanti."},
}

// SiteOptions configures the static site.
type SiteOptions struct {
	Title string
	// Base is the URL prefix, e.g. "/help/"; default "/".
	Base string
	// API is the URL of Service.Handler, e.g. "/api/help". Empty builds a
	// purely static site with no widgets and no script.
	API string
	// Strings overrides the labels chosen from UIStrings by the center's Lang.
	Strings *Strings
}

// Page is one generated file: its path relative to the output root.
type Page struct {
	Path string
	Body []byte
}

type pageData struct {
	Title, Lang, Base, API, FrameSrc string
	Categories                       []*Category
	Category                         *Category
	Article                          *Article
	EmbedURL                         string
	T                                Strings
	Messages                         Strings
}

// Pages renders the site: index.html, <category>/index.html,
// <category>/<article>.html (served extensionless, like book),
// help.css, help.json (Export without feedback) and, when API is set,
// help.js.
func Pages(c *Center, opts SiteOptions) ([]Page, error) {
	base := "/" + strings.Trim(opts.Base, "/") + "/"
	if base == "//" {
		base = "/"
	}
	t, ok := UIStrings[strings.ToLower(strings.SplitN(c.Lang, "-", 2)[0])]
	if !ok {
		t = UIStrings["en"]
	}
	if opts.Strings != nil {
		t = *opts.Strings
	}
	d := pageData{Title: cmpOr(opts.Title, t.Categories), Lang: c.Lang, Base: base, API: opts.API,
		FrameSrc: strings.Join(EmbedOrigins(), " "), Categories: c.Categories, T: t, Messages: t}
	var out []Page
	render := func(p string, pd pageData) error {
		var b bytes.Buffer
		if err := pageTmpl.Execute(&b, pd); err != nil {
			return fmt.Errorf("help: render %s: %w", p, err)
		}
		out = append(out, Page{Path: p, Body: b.Bytes()})
		return nil
	}
	if err := render("index.html", d); err != nil {
		return nil, err
	}
	for _, cat := range c.Categories {
		cd := d
		cd.Category = cat
		if err := render(cat.Slug+"/index.html", cd); err != nil {
			return nil, err
		}
		for _, a := range cat.Articles {
			ad := cd
			ad.Article, ad.Lang = a, a.Lang
			if a.Video != nil {
				u, err := a.Video.EmbedURL()
				if err != nil {
					return nil, &BuildError{File: a.File, Field: "video", Msg: err.Error()}
				}
				ad.EmbedURL = u
			}
			if err := render(cat.Slug+"/"+a.Slug+".html", ad); err != nil {
				return nil, err
			}
		}
	}
	export, err := json.MarshalIndent(Export(c, nil, nil), "", "  ")
	if err != nil {
		return nil, err
	}
	out = append(out, Page{Path: "help.css", Body: []byte(book.BookCSS() + helpCSS)},
		Page{Path: "help.json", Body: append(export, '\n')})
	if opts.API != "" {
		js, err := files.ReadFile("templates/help.js")
		if err != nil {
			return nil, err
		}
		out = append(out, Page{Path: "help.js", Body: js})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// Build writes Pages under dir and returns the written paths, sorted.
func Build(c *Center, dir string, opts SiteOptions) ([]string, error) {
	pages, err := Pages(c, opts)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range pages {
		full := filepath.Join(dir, filepath.FromSlash(p.Path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, p.Body, 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, full)
	}
	return paths, nil
}
