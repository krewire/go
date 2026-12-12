package landing

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type failTransport struct{ t *testing.T }

func (f failTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("unexpected network request to %s", r.URL)
	return nil, errors.New("network disabled in test")
}

func TestDraftPreview(t *testing.T) {
	e, _ := newEditor(t)
	rec := mustCreate(t, e, textPage("sale", "Secret draft", "unreleased"))
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	signer := &PreviewSigner{Key: []byte(strings.Repeat("k", 32)), TTL: 30 * time.Minute, Now: func() time.Time { return now }}
	h := mustRenderer(t).Handler(HandlerOptions{Store: e, Drafts: e, Preview: signer,
		Tenant: func(*http.Request) (string, error) { return "acme", nil }})

	if res := serve(t, h, "/sale", "", ""); res.Code != http.StatusNotFound || strings.Contains(res.Body.String(), "Secret draft") {
		t.Fatalf("public draft: %d", res.Code)
	}
	link, err := signer.Link("https://shop.example/", "acme", "sale")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link.URL)
	if u.Host != "shop.example" || u.Path != "/sale" || !link.Expires.Equal(now.Add(30*time.Minute)) {
		t.Fatalf("link = %+v", link)
	}
	res := serve(t, h, u.RequestURI(), "", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Secret draft") {
		t.Fatalf("valid preview: %d", res.Code)
	}
	if res.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(res.Header().Get("X-Robots-Tag"), "noindex") {
		t.Errorf("preview headers: %v", res.Header())
	}

	tok := u.Query().Get(PreviewParam)
	for name, path := range map[string]string{
		"other slug":  "/other?preview=" + url.QueryEscape(tok),
		"tampered":    "/sale?preview=" + url.QueryEscape(tok[:len(tok)-2]+"xx"),
		"garbage":     "/sale?preview=abc",
		"wrong token": "/sale?preview=" + url.QueryEscape(mustToken(t, &PreviewSigner{Key: []byte(strings.Repeat("z", 32))}, "acme", "sale")),
	} {
		if res := serve(t, h, path, "", ""); res.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, res.Code)
		}
	}
	if err := signer.Verify(tok, "other-tenant", "sale"); !errors.Is(err, ErrPreviewInvalid) {
		t.Errorf("token valid for another tenant: %v", err)
	}

	now = now.Add(31 * time.Minute)
	if err := signer.Verify(tok, "acme", "sale"); !errors.Is(err, ErrPreviewExpired) {
		t.Errorf("expired token: %v", err)
	}
	if res := serve(t, h, u.RequestURI(), "", ""); res.Code != http.StatusNotFound {
		t.Errorf("expired preview served: %d", res.Code)
	}

	// Publishing makes the page public; the public URL still never shows
	// later draft edits.
	rec, _ = e.Publish(bg, human, "acme", "sale", rec.Version)
	e.Save(bg, human, "acme", "sale", rec.Version, textPage("", "Newer draft"))
	if body := serve(t, h, "/sale", "", "").Body.String(); !strings.Contains(body, "Secret draft") || strings.Contains(body, "Newer draft") {
		t.Error("public page does not show the published revision")
	}
}

func mustToken(t *testing.T, s *PreviewSigner, tenant, slug string) string {
	t.Helper()
	tok, _, err := s.Token(tenant, slug)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestPreviewQRIsLocal(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = failTransport{t}
	defer func() { http.DefaultTransport = old }()
	link, err := (&PreviewSigner{Key: make([]byte, 32)}).Link("https://shop.example", "acme", IndexSlug)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link.URL, "https://shop.example/?preview=") || !strings.HasPrefix(link.QR, "data:image/svg+xml;base64,") {
		t.Fatalf("link = %+v", link)
	}
	if _, _, err := (&PreviewSigner{Key: []byte("short")}).Token("a", "b"); err == nil {
		t.Error("short key accepted")
	}
}
