package media_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	kfs "github.com/krewire/krewire/fs"
	"github.com/krewire/krewire/storage"
	"github.com/krewire/krewire/web/media"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func gifBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, image.NewPaletted(image.Rect(0, 0, 2, 2), []color.Color{color.Black, color.White}), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webpBytes is a minimal VP8L header for a 3x2 image.
func webpBytes() []byte {
	b := []byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f")
	v := uint32(3-1) | uint32(2-1)<<14
	b = append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	return append(b, make([]byte, 16)...)
}

type file struct {
	field, name, ctype string
	data               []byte
}

func body(t *testing.T, files ...file) (*bytes.Buffer, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for _, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+f.field+`"; filename="`+f.name+`"`)
		h.Set("Content-Type", f.ctype)
		pw, _ := mw.CreatePart(h)
		_, _ = pw.Write(f.data)
	}
	_ = mw.Close()
	return &b, mw.FormDataContentType()
}

type fixture struct {
	dir   string
	local *storage.Local
	up    *media.Uploader
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	local, err := storage.NewLocal(dir, kfs.Default)
	if err != nil {
		t.Fatal(err)
	}
	local.PublicBase = "/media"
	up := &media.Uploader{Store: local, Fields: map[string]media.Policy{"image": {MaxBytes: 64 << 10}},
		Tenant: func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Tenant"), nil },
		Index:  &media.MemoryIndex{}, Now: func() time.Time { return time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC) }}
	return &fixture{dir: dir, local: local, up: up}
}

func (f *fixture) post(t *testing.T, tenant string, files ...file) (*httptest.ResponseRecorder, []media.Media) {
	t.Helper()
	b, ct := body(t, files...)
	req := httptest.NewRequest(http.MethodPost, "/upload", b)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-Test-Tenant", tenant)
	rec := httptest.NewRecorder()
	f.up.ServeHTTP(rec, req)
	var out struct{ Files []media.Media }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out.Files
}

func code(rec *httptest.ResponseRecorder) string {
	var e struct{ Error struct{ Code string } }
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	return e.Error.Code
}

func TestHTMLRenamedToJPGIsRejected(t *testing.T) {
	f := newFixture(t)
	rec, _ := f.post(t, "acme", file{"image", "cat.jpg", "image/jpeg", []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")})
	if rec.Code != http.StatusUnsupportedMediaType || code(rec) != "type_not_allowed" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestPolyglotsAndTypeMismatchAreRejected(t *testing.T) {
	poly := append(gifBytes(t), []byte("<script>alert(document.cookie)</script>")...)
	cases := map[string]struct {
		data     []byte
		declared string
		want     error
	}{
		"gif+script":   {poly, "image/gif", media.ErrEmbeddedMarkup},
		"png-as-jpeg":  {pngBytes(t, 2, 2), "image/jpeg", media.ErrTypeMismatch},
		"truncated":    {pngBytes(t, 4, 4)[:60], "image/png", media.ErrInvalidImage},
		"php-in-png":   {append(pngBytes(t, 2, 2), []byte("<?php system($_GET[c]); ?>")...), "image/png", media.ErrEmbeddedMarkup},
		"svg-default":  {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"></svg>`), "image/svg+xml", media.ErrTypeNotAllowed},
		"too-big-dims": {pngBytes(t, 300, 2), "image/png", media.ErrDimensions},
	}
	for name, c := range cases {
		_, _, _, err := media.Inspect(c.data, c.declared, media.Policy{MaxWidth: 256})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	for name, data := range map[string][]byte{"png": pngBytes(t, 3, 2), "gif": gifBytes(t), "webp": webpBytes()} {
		ct, w, h, err := media.Inspect(data, "application/octet-stream", media.Policy{})
		if err != nil || w == 0 || h == 0 || !strings.HasPrefix(ct, "image/") {
			t.Errorf("%s rejected: %v", name, err)
		}
	}
}

func TestSVGPolicy(t *testing.T) {
	p := media.Policy{AllowSVG: true, Types: []string{media.TypePNG}}
	ok := `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="10" height="20"><rect width="5" height="5" fill="url(#g)"/></svg>`
	if ct, w, h, err := media.Inspect([]byte(ok), "image/svg+xml", p); err != nil || ct != media.TypeSVG || w != 10 || h != 20 {
		t.Fatalf("clean svg: %s %d %d %v", ct, w, h, err)
	}
	for name, s := range map[string]string{
		"script":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"onload":   `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`,
		"external": `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="https://evil.example/x.png"/></svg>`,
		"entity":   `<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg xmlns="http://www.w3.org/2000/svg">&x;</svg>`,
		"foreign":  `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><body xmlns="http://www.w3.org/1999/xhtml"/></foreignObject></svg>`,
		"css":      `<svg xmlns="http://www.w3.org/2000/svg"><style>@import url(https://evil.example/a.css);</style></svg>`,
	} {
		if _, _, _, err := media.Inspect([]byte(s), "", p); err == nil {
			t.Errorf("%s svg accepted", name)
		}
	}
}

func TestOversizedUploadRejectedBeforeFullRead(t *testing.T) {
	f := newFixture(t)
	rec, _ := f.post(t, "acme", file{"image", "big.png", "image/png", bytes.Repeat([]byte{0x89}, 65<<10)})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d", rec.Code)
	}
	// A 1 GiB streamed body with unknown length: the handler stops reading
	// at its request cap instead of consuming it all.
	head := "--b\r\nContent-Disposition: form-data; name=\"image\"; filename=\"x.png\"\r\nContent-Type: image/png\r\n\r\n"
	cr := &countingReader{r: io.MultiReader(strings.NewReader(head), zeroReader{})}
	req := httptest.NewRequest(http.MethodPost, "/upload", cr)
	req.ContentLength = -1
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	req.Header.Set("X-Test-Tenant", "acme")
	rec = httptest.NewRecorder()
	f.up.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || cr.n > (64<<10)*10+(64<<10)+8192 {
		t.Fatalf("status %d after reading %d bytes", rec.Code, cr.n)
	}
	req = httptest.NewRequest(http.MethodPost, "/upload", &countingReader{r: zeroReader{}})
	req.ContentLength = 1 << 30
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	req.Header.Set("X-Test-Tenant", "acme")
	rec = httptest.NewRecorder()
	f.up.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("declared oversized body: %d", rec.Code)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.n > 1<<30 {
		return 0, io.EOF
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func TestKeysAreRandomTenantScopedAndMetadataIsStructured(t *testing.T) {
	f := newFixture(t)
	img := pngBytes(t, 3, 2)
	rec, files := f.post(t, "acme", file{"image", "../../etc/passwd.png", "image/png", img})
	if rec.Code != http.StatusCreated || len(files) != 1 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	m := files[0]
	if !regexp.MustCompile(`^acme/2026/12/[0-9a-f]{32}\.png$`).MatchString(m.Key) {
		t.Fatalf("key %q", m.Key)
	}
	if m.OriginalName != "passwd.png" || m.ContentType != "image/png" || m.Size != int64(len(img)) ||
		m.Width != 3 || m.Height != 2 || len(m.SHA256) != 64 || m.URL != "/media/"+m.Key {
		t.Fatalf("metadata = %+v", m)
	}
	var raw map[string][]map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	for _, k := range []string{"key", "content_type", "size", "width", "height", "sha256"} {
		if _, ok := raw["files"][0][k]; !ok {
			t.Errorf("response lacks %s", k)
		}
	}
	_, again := f.post(t, "acme", file{"image", "copy.png", "image/png", img})
	if len(again) != 1 || !again[0].Duplicate || again[0].Key != m.Key {
		t.Fatalf("duplicate not detected by hash: %+v", again)
	}
	for _, bad := range []string{"../x", "ACME", "a/b", ""} {
		if rec, _ := f.post(t, bad, file{"image", "a.png", "image/png", img}); rec.Code != http.StatusUnauthorized {
			t.Errorf("tenant %q accepted: %d", bad, rec.Code)
		}
	}
	if rec, _ := f.post(t, "acme", file{"avatar", "a.png", "image/png", img}); code(rec) != "unknown_field" {
		t.Fatal("unknown field accepted")
	}
}

func TestTenantsCannotTouchEachOther(t *testing.T) {
	f := newFixture(t)
	_, a := f.post(t, "tenant-a", file{"image", "a.png", "image/png", pngBytes(t, 2, 2)})
	_, b := f.post(t, "tenant-b", file{"image", "a.png", "image/png", pngBytes(t, 2, 3)})
	if len(a) != 1 || len(b) != 1 || !strings.HasPrefix(b[0].Key, "tenant-b/") || a[0].Key == b[0].Key {
		t.Fatalf("keys %v %v", a, b)
	}
	del := f.up.DeleteHandler()
	for _, key := range []string{a[0].Key, "tenant-b/../" + a[0].Key, "../" + a[0].Key, "/" + a[0].Key} {
		req := httptest.NewRequest(http.MethodDelete, "/media?key="+key, nil)
		req.Header.Set("X-Test-Tenant", "tenant-b")
		rec := httptest.NewRecorder()
		del.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), f.dir) {
			t.Fatalf("tenant-b deleting %q: %d %s", key, rec.Code, rec.Body)
		}
	}
	if _, err := f.local.Stat(a[0].Key); err != nil {
		t.Fatal("tenant-a file was deleted by tenant-b")
	}
	req := httptest.NewRequest(http.MethodDelete, "/media?key="+a[0].Key, nil)
	req.Header.Set("X-Test-Tenant", "tenant-a")
	rec := httptest.NewRecorder()
	del.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("owner delete = %d", rec.Code)
	}
}

func TestRollbackWhenALaterFileFails(t *testing.T) {
	f := newFixture(t)
	rec, _ := f.post(t, "acme", file{"image", "ok.png", "image/png", pngBytes(t, 2, 2)}, file{"image", "bad.jpg", "image/jpeg", []byte("<html>")})
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("got %d", rec.Code)
	}
	objs, _ := f.local.List("acme/")
	if len(objs) != 0 {
		t.Fatalf("partial upload left %v", objs)
	}
}

func TestPublicURLsFollowConfiguration(t *testing.T) {
	f := newFixture(t)
	_, files := f.post(t, "acme", file{"image", "a.png", "image/png", pngBytes(t, 2, 2)})
	key := files[0].Key
	f.local.PublicBase = "https://cdn.example.com/assets"
	u, err := f.up.URL(key)
	if err != nil || u != "https://cdn.example.com/assets/"+key {
		t.Fatalf("url after base change = %s %v", u, err)
	}
}

func TestFileServerHeadersAndTraversal(t *testing.T) {
	f := newFixture(t)
	_, files := f.post(t, "acme", file{"image", "a.png", "image/png", pngBytes(t, 2, 2)})
	_ = os.WriteFile(filepath.Join(f.dir, "acme", "evil.svg"), []byte(`<svg onload="alert(1)"/>`), 0o600)
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "secret.png"), []byte("secret"), 0o600)
	_ = os.Symlink(outside, filepath.Join(f.dir, "acme", "link"))
	srv := httptest.NewServer(http.StripPrefix("/media", media.FileServer{Dir: f.dir}))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/media/" + files[0].Key)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("serve: %v %v", resp, err)
	}
	resp.Body.Close()
	h := resp.Header
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Type") != "image/png" ||
		!strings.Contains(h.Get("Cache-Control"), "immutable") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("headers = %v", h)
	}
	for _, p := range []string{"/media/acme/evil.svg", "/media/acme/link/secret.png", "/media/../go.mod", "/media/acme/%2e%2e/%2e%2e/x.png", "/media/acme/2026", "/media/acme/missing.png"} {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound || strings.Contains(string(b), f.dir) || strings.Contains(string(b), "secret") {
			t.Errorf("%s: %d %q", p, resp.StatusCode, b)
		}
	}
	_ = os.WriteFile(filepath.Join(f.dir, "acme", "ok.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o600)
	rec := httptest.NewRecorder()
	media.FileServer{Dir: f.dir, AllowSVG: true}.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/acme/ok.svg", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Disposition") != "attachment" || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("svg when enabled: %d %v", rec.Code, rec.Header())
	}
}

func TestSweepDeletesOnlyOldOrphans(t *testing.T) {
	f := newFixture(t)
	_, keep := f.post(t, "acme", file{"image", "a.png", "image/png", pngBytes(t, 2, 2)})
	_, orphan := f.post(t, "acme", file{"image", "b.png", "image/png", pngBytes(t, 2, 4)})
	var hooked []string
	f.up.OnDelete = func(_ context.Context, _, key string) { hooked = append(hooked, key) }
	ref := func(k string) bool { return k == keep[0].Key }
	if got, _ := f.up.Sweep(t.Context(), "acme", ref, time.Now().Add(-time.Hour)); len(got) != 0 {
		t.Fatalf("grace period ignored: %v", got)
	}
	got, err := f.up.Sweep(t.Context(), "acme", ref, time.Now().Add(time.Hour))
	if err != nil || len(got) != 1 || got[0] != orphan[0].Key || len(hooked) != 1 {
		t.Fatalf("sweep = %v %v hooked=%v", got, err, hooked)
	}
}
