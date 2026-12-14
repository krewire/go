package assets

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
)

// AutoBundle serves content-hashed CSS/JS bundles with immutable caching
// and automatically injects <link> and <script> tags into HTML responses
// before </head>.
type AutoBundle struct {
	css     []byte
	js      []byte
	cssPath string
	jsPath  string
	cssETag string
	jsETag  string
	headTag []byte
}

// NewAutoBundle creates a content-hashed CSS/JS asset bundle with automatic HTML injection.
func NewAutoBundle(css, js []byte) *AutoBundle {
	b := &AutoBundle{
		css: css,
		js:  js,
	}
	var tags strings.Builder
	if len(css) > 0 {
		b.cssPath = "/assets/krewire." + hash8(css) + ".css"
		b.cssETag = ETag(css)
		tags.WriteString(`  <link rel="stylesheet" href="`)
		tags.WriteString(b.cssPath)
		tags.WriteString("\">\n")
	}
	if len(js) > 0 {
		b.jsPath = "/assets/krewire." + hash8(js) + ".js"
		b.jsETag = ETag(js)
		tags.WriteString(`  <script src="`)
		tags.WriteString(b.jsPath)
		tags.WriteString("\" defer></script>\n")
	}
	b.headTag = []byte(tags.String())
	return b
}

// CSSPath returns the fingerprinted CSS URL path.
func (b *AutoBundle) CSSPath() string { return b.cssPath }

// JSPath returns the fingerprinted JS URL path.
func (b *AutoBundle) JSPath() string { return b.jsPath }

// Middleware serves the fingerprinted assets and auto-injects them into HTML
// responses before </head>.
func (b *AutoBundle) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b.cssPath != "" && r.URL.Path == b.cssPath {
			serveImmutableAsset(w, r, b.css, "text/css; charset=utf-8", b.cssETag)
			return
		}
		if b.jsPath != "" && r.URL.Path == b.jsPath {
			serveImmutableAsset(w, r, b.js, "application/javascript; charset=utf-8", b.jsETag)
			return
		}

		if len(b.headTag) == 0 || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			next.ServeHTTP(w, r)
			return
		}

		rec := &htmlCapture{header: make(http.Header), status: http.StatusOK}
		next.ServeHTTP(rec, r)

		for k, vals := range rec.header {
			if strings.EqualFold(k, "Content-Length") {
				continue
			}
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}

		body := rec.buf.Bytes()
		ct := rec.header.Get("Content-Type")
		if strings.Contains(strings.ToLower(ct), "text/html") && len(body) > 0 {
			body = injectBeforeHeadEnd(body, b.headTag, b.cssPath, b.jsPath)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(rec.status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	})
}

func serveImmutableAsset(w http.ResponseWriter, r *http.Request, data []byte, contentType, etag string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", etag)
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func injectBeforeHeadEnd(html, tags []byte, cssPath, jsPath string) []byte {
	if (cssPath != "" && bytes.Contains(html, []byte(cssPath))) ||
		(jsPath != "" && bytes.Contains(html, []byte(jsPath))) {
		return html
	}
	idx := bytes.Index(bytes.ToLower(html), []byte("</head>"))
	if idx < 0 {
		return html
	}
	out := make([]byte, 0, len(html)+len(tags))
	out = append(out, html[:idx]...)
	out = append(out, tags...)
	out = append(out, html[idx:]...)
	return out
}

type htmlCapture struct {
	header http.Header
	buf    bytes.Buffer
	status int
	wrote  bool
}

func (c *htmlCapture) Header() http.Header { return c.header }
func (c *htmlCapture) WriteHeader(code int) {
	if !c.wrote {
		c.status = code
		c.wrote = true
	}
}
func (c *htmlCapture) Write(p []byte) (int, error) {
	if !c.wrote {
		c.status = http.StatusOK
		c.wrote = true
	}
	return c.buf.Write(p)
}
