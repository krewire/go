package media

import (
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/krewire/krewire/sec"
	"github.com/krewire/krewire/storage"
)

// ContentSecurityPolicy is sent with every served file: media never runs
// script, even when opened directly.
const ContentSecurityPolicy = "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; sandbox"

// FileServer serves a Local store's directory for GET and HEAD. Mount it
// with http.StripPrefix at the store's PublicBase path. Keys are validated
// with storage.ValidateKey and sec.SafePath and opened through os.Root, so
// neither traversal nor symlinks reach outside Dir. Content-Type comes from
// the key's extension (which Uploader derived from the sniffed type), never
// from sniffing at serve time.
type FileServer struct {
	Dir string
	// AllowSVG serves .svg files (as attachments); otherwise they are 404.
	AllowSVG bool
	// CacheControl defaults to a year, immutable: keys are random and never
	// rewritten.
	CacheControl string
}

func (s FileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/")
	ct, ok := typeForExt(path.Ext(key))
	if !ok || ct == TypeSVG && !s.AllowSVG || storage.ValidateKey(key) != nil {
		http.NotFound(w, r)
		return
	}
	if _, err := sec.SafePath(s.Dir, key, sec.WithRejectAbsolute()); err != nil {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, err := root.Open(key)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Security-Policy", ContentSecurityPolicy)
	cc := s.CacheControl
	if cc == "" {
		cc = "public, max-age=31536000, immutable"
	}
	h.Set("Cache-Control", cc)
	if ct == TypeSVG {
		h.Set("Content-Disposition", "attachment")
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}
