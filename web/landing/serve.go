package landing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/krewire/krewire/web/pixel"
	"github.com/krewire/krewire/web/ssg"
)

// PageStore is the read path of page storage: published pages only. The
// write path, drafts and revisions are EditStore and Editor; implementations
// live outside web so web never imports orm or cloud.
type PageStore interface {
	// Page returns the published page of a tenant, or ErrNotFound.
	Page(ctx context.Context, tenant, slug string) (Page, error)
	// Published lists the slugs of a tenant's published pages.
	Published(ctx context.Context, tenant string) ([]string, error)
}

// ThemeProvider is optionally implemented by a PageStore to supply the store
// default theme (page width and font) of a tenant.
type ThemeProvider interface {
	Theme(ctx context.Context, tenant string) (Theme, error)
}

// HandlerOptions configures the SSR handler.
type HandlerOptions struct {
	Store PageStore
	// Tenant resolves the tenant of a request. Wire it to the tenant
	// resolver of krewire/krewire#842; nil serves the single tenant "".
	Tenant func(*http.Request) (string, error)
	// Viewer reports whether the visitor is logged in; nil treats every
	// visitor as anonymous.
	Viewer func(*http.Request) Viewer
	// Drafts and Preview enable signed draft previews: a request with a
	// valid ?preview= token renders the draft. Without them, or with an
	// invalid or expired token, drafts are 404 like any missing page.
	Drafts  DraftStore
	Preview *PreviewSigner
	// CSP, when set, is the base Content-Security-Policy (for example
	// "default-src 'self'; img-src 'self' data:"). The handler sends it per
	// response with a fresh nonce on script-src and style-src, and adds the
	// pixel sources only when the page loads pixels. Do not also set a
	// static CSP (web.SecurityHeaders) on these routes: browsers enforce
	// both policies, and the static one would block the nonce'd scripts.
	CSP string
	// ConsentAction is the route of pixel.ConsentHandler; with pixels that
	// need consent and no choice yet, the page shows a consent banner.
	ConsentAction string
	// Purchase returns the completed order on a success page (nil on other
	// pages). It must verify the order belongs to the visitor.
	Purchase func(*http.Request) *pixel.Order
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,127}$`)

// IndexSlug is the slug served at "/".
const IndexSlug = "index"

// Handler serves stored pages: "/" renders the "index" page and "/<slug>"
// (or "/<slug>.html") the page with that slug. The response is byte-for-byte
// what Export writes for an anonymous visitor.
func (r *Renderer) Handler(o HandlerOptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		slug := strings.TrimSuffix(strings.Trim(req.URL.Path, "/"), ".html")
		if slug == "" {
			slug = IndexSlug
		}
		if !slugRe.MatchString(slug) {
			http.NotFound(w, req)
			return
		}
		tenant := ""
		if o.Tenant != nil {
			t, err := o.Tenant(req)
			if err != nil {
				http.NotFound(w, req)
				return
			}
			tenant = t
		}
		viewer := Viewer{}
		if o.Viewer != nil {
			viewer = o.Viewer(req)
		}
		ctx := req.Context()
		var page Page
		var err error
		token := req.URL.Query().Get(PreviewParam)
		preview := token != ""
		if preview {
			if o.Drafts == nil || o.Preview == nil || o.Preview.Verify(token, tenant, slug) != nil {
				http.NotFound(w, req)
				return
			}
			page, err = o.Drafts.Draft(ctx, tenant, slug)
		} else {
			page, err = o.Store.Page(ctx, tenant, slug)
		}
		if errors.Is(err, ErrNotFound) {
			http.NotFound(w, req)
			return
		}
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		rr := storeRequest(ctx, o.Store, tenant)
		rr.Viewer, rr.Consent = viewer, pixel.FromRequest(req)
		rr.ConsentAction, rr.Path = o.ConsentAction, req.URL.Path
		if preview {
			// Opening a draft must not count in the ad accounts.
			rr.ConsentMode, rr.Consent, rr.ConsentAction = pixel.ModeOptIn, pixel.Consent{}, ""
		}
		if o.CSP != "" {
			rr.Nonce = pixel.NewNonce()
		}
		if o.Purchase != nil && !preview {
			rr.Purchase = o.Purchase(req)
		}
		res, err := r.RenderPage(ctx, rr, page)
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		h := w.Header()
		if o.CSP != "" {
			h.Set("Content-Security-Policy", pixel.CSP(o.CSP, rr.Nonce, res.Pixels.Platforms()))
		}
		if len(res.Pixels.Pixels) > 0 || rr.Purchase != nil {
			// The HTML depends on the consent cookie (and the order).
			h.Set("Cache-Control", "private, no-store")
			h.Add("Vary", "Cookie")
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("X-Content-Type-Options", "nosniff")
		if preview {
			h.Set("Cache-Control", "private, no-store")
			h.Set("X-Robots-Tag", "noindex, nofollow")
			h.Set("Referrer-Policy", "no-referrer") // the token is in the URL
		} else if loginDependent(page.Sections) {
			// The HTML differs per visitor: never share it between them.
			h.Set("Cache-Control", "private, no-store")
			h.Add("Vary", "Cookie")
		}
		if req.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(res.HTML)
	})
}

// Export renders every published page of a tenant for an anonymous visitor
// and registers it on site as a static file ("index.html", "<slug>.html"),
// so ssg's Build writes it. It returns the registered file names.
func (r *Renderer) Export(ctx context.Context, store PageStore, tenant string, site *ssg.Site) ([]string, error) {
	slugs, err := store.Published(ctx, tenant)
	if err != nil {
		return nil, err
	}
	rr := storeRequest(ctx, store, tenant)
	var files []string
	for _, slug := range slugs {
		if !slugRe.MatchString(slug) {
			return nil, fmt.Errorf("landing: export: invalid slug %q", slug)
		}
		page, err := store.Page(ctx, tenant, slug)
		if err != nil {
			return nil, fmt.Errorf("landing: export %q: %w", slug, err)
		}
		body, err := r.Render(ctx, rr, page)
		if err != nil {
			return nil, err
		}
		name := slug + ".html"
		site.Asset(name, string(body))
		files = append(files, name)
	}
	return files, nil
}

// storeRequest fills a Request with the store defaults: settings (theme,
// pixels, consent mode) when the store is a SettingsSource, else the theme
// of a ThemeProvider. A static export has no visitor consent, so with the
// default opt-in mode it never contains pixels.
func storeRequest(ctx context.Context, store PageStore, tenant string) Request {
	req := Request{Tenant: tenant}
	if ss, ok := store.(SettingsSource); ok {
		if s, err := ss.StoreSettings(ctx, tenant); err == nil {
			req.Theme, req.Pixels, req.ConsentMode = s.Theme, s.Pixels, s.ConsentMode
		}
	} else if tp, ok := store.(ThemeProvider); ok {
		if t, err := tp.Theme(ctx, tenant); err == nil {
			req.Theme = t
		}
	}
	return req
}

func loginDependent(secs []Section) bool {
	for _, s := range secs {
		if s.Visibility.Login == "member" || s.Visibility.Login == "guest" || loginDependent(s.Children) {
			return true
		}
	}
	return false
}
