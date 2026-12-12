package media

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/storage"
)

// Media is the structured result of one upload. Persist Key (and the hash);
// URL is derived from storage configuration and should be rebuilt at render
// time with Uploader.URL.
type Media struct {
	Key          string    `json:"key"`
	URL          string    `json:"url,omitempty"`
	Tenant       string    `json:"tenant"`
	Field        string    `json:"field"`
	ContentType  string    `json:"content_type"`
	Size         int64     `json:"size"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	SHA256       string    `json:"sha256"`
	OriginalName string    `json:"original_name,omitempty"`
	Duplicate    bool      `json:"duplicate,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Index optionally records uploads so duplicates are found by hash.
type Index interface {
	ByHash(ctx context.Context, tenant, sha256 string) (Media, bool, error)
	Put(ctx context.Context, m Media) error
	Remove(ctx context.Context, tenant, key string) error
}

// Uploader validates uploads and writes them to Store under tenant keys.
type Uploader struct {
	Store storage.Store
	// Fields maps each accepted multipart field to its policy; other
	// fields are rejected.
	Fields map[string]Policy
	// Tenant resolves the tenant of a request (for example from the #842
	// tenant middleware). It must not trust client-supplied input.
	Tenant func(r *http.Request) (string, error)
	// MaxFiles bounds files per request (default 10).
	MaxFiles int
	Index    Index
	// OnDelete is called after an object is deleted (by Delete or Sweep).
	OnDelete func(ctx context.Context, tenant, key string)
	Now      func() time.Time
	Logger   *slog.Logger
}

var tenantRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

var (
	errNoTenant = fail(http.StatusUnauthorized, "no_tenant", "tenant could not be resolved")
	errNotFound = fail(http.StatusNotFound, "not_found", "media not found")
	errBadReq   = fail(http.StatusBadRequest, "bad_request", "malformed upload request")
	errField    = fail(http.StatusBadRequest, "unknown_field", "upload field is not accepted")
	errTooMany  = fail(http.StatusBadRequest, "too_many_files", "too many files in one request")
	errInternal = fail(http.StatusInternalServerError, "storage_error", "upload failed")
)

func (u *Uploader) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

func (u *Uploader) log() *slog.Logger {
	if u.Logger != nil {
		return u.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (u *Uploader) maxFiles() int {
	if u.MaxFiles > 0 {
		return u.MaxFiles
	}
	return 10
}

// maxRequest bounds the whole multipart body: every file at its field limit
// plus a fixed allowance for part headers.
func (u *Uploader) maxRequest() int64 {
	var largest int64
	for _, p := range u.Fields {
		largest = max(largest, p.resolved().MaxBytes)
	}
	return largest*int64(u.maxFiles()) + 64<<10
}

func (u *Uploader) tenant(r *http.Request) (string, error) {
	if u.Tenant == nil {
		return "", errNoTenant
	}
	t, err := u.Tenant(r)
	if err != nil || !tenantRe.MatchString(t) {
		return "", errNoTenant
	}
	return t, nil
}

// URL builds the public URL of key from storage configuration.
func (u *Uploader) URL(key string) (string, error) {
	if s, ok := u.Store.(storage.URLer); ok {
		return s.URL(key)
	}
	return "", storage.ErrNoPublicURL
}

func randomName() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Save validates one file and stores it under a fresh tenant key. The
// filename is kept only as metadata; nothing user-controlled reaches the key.
func (u *Uploader) Save(ctx context.Context, tenant, field, filename, declared string, data []byte) (Media, error) {
	if !tenantRe.MatchString(tenant) {
		return Media{}, errNoTenant
	}
	p, ok := u.Fields[field]
	if !ok {
		return Media{}, errField
	}
	ct, w, h, err := Inspect(data, declared, p)
	if err != nil {
		return Media{}, err
	}
	sum := sha256.Sum256(data)
	m := Media{Tenant: tenant, Field: field, ContentType: ct, Size: int64(len(data)), Width: w, Height: h,
		SHA256: hex.EncodeToString(sum[:]), OriginalName: cleanName(filename), CreatedAt: u.now().UTC()}
	if u.Index != nil {
		if prev, found, err := u.Index.ByHash(ctx, tenant, m.SHA256); err != nil {
			return Media{}, errInternal
		} else if found {
			prev.Duplicate = true
			prev.URL, _ = u.URL(prev.Key)
			return prev, nil
		}
	}
	for attempt := 0; ; attempt++ {
		m.Key = tenant + "/" + m.CreatedAt.Format("2006/01") + "/" + randomName() + extensions[ct]
		if _, err := u.Store.Stat(m.Key); err != nil || attempt == 2 {
			break
		}
	}
	if err := storage.ValidateKey(m.Key); err != nil {
		return Media{}, errInternal
	}
	if err := u.Store.Put(m.Key, data); err != nil {
		u.log().Error("media: store failed", "tenant", tenant, "error", err)
		return Media{}, errInternal
	}
	if u.Index != nil {
		if err := u.Index.Put(ctx, m); err != nil {
			_ = u.Store.Delete(m.Key)
			return Media{}, errInternal
		}
	}
	m.URL, _ = u.URL(m.Key)
	return m, nil
}

// owned reports whether key is a valid key inside tenant's namespace.
func owned(tenant, key string) bool {
	return tenantRe.MatchString(tenant) && storage.ValidateKey(key) == nil && strings.HasPrefix(key, tenant+"/")
}

// Delete removes key if it belongs to tenant. A key of another tenant is
// reported as not found, so tenants cannot probe each other's keys.
func (u *Uploader) Delete(ctx context.Context, tenant, key string) error {
	if !owned(tenant, key) {
		return errNotFound
	}
	if _, err := u.Store.Stat(key); err != nil {
		return errNotFound
	}
	if err := u.Store.Delete(key); err != nil {
		return errInternal
	}
	if u.Index != nil {
		_ = u.Index.Remove(ctx, tenant, key)
	}
	if u.OnDelete != nil {
		u.OnDelete(ctx, tenant, key)
	}
	return nil
}

// Sweep deletes the tenant's objects that referenced reports unused and
// that are older than olderThan (a grace period for uploads not yet saved
// by the application). The store must implement storage.Lister.
func (u *Uploader) Sweep(ctx context.Context, tenant string, referenced func(key string) bool, olderThan time.Time) ([]string, error) {
	l, ok := u.Store.(storage.Lister)
	if !ok || !tenantRe.MatchString(tenant) {
		return nil, errors.ErrUnsupported
	}
	objs, err := l.List(tenant + "/")
	if err != nil {
		return nil, err
	}
	var deleted []string
	for _, o := range objs {
		if ctx.Err() != nil {
			return deleted, ctx.Err()
		}
		if referenced(o.Key) || !o.ModTime.Before(olderThan) {
			continue
		}
		if err := u.Delete(ctx, tenant, o.Key); err != nil {
			return deleted, err
		}
		deleted = append(deleted, o.Key)
	}
	return deleted, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var e *Error
	if !errors.As(err, &e) {
		e = errInternal
	}
	writeJSON(w, e.Status, map[string]*Error{"error": e})
}

// ServeHTTP accepts POST multipart uploads and answers 201 with
// {"files":[Media...]}. The body is capped with http.MaxBytesReader before
// anything is read, and each file is read at most to its field limit + 1.
// Either every file of a request is stored or none is.
func (u *Uploader) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeErr(w, fail(http.StatusMethodNotAllowed, "method_not_allowed", "use POST"))
		return
	}
	tenant, err := u.tenant(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	limit := u.maxRequest()
	if r.ContentLength > limit {
		writeErr(w, ErrTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, errBadReq)
		return
	}
	var saved []Media
	rollback := func(err error) {
		for _, m := range saved {
			if !m.Duplicate {
				_ = u.Delete(r.Context(), tenant, m.Key)
			}
		}
		writeErr(w, err)
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			rollback(ErrTooLarge)
			return
		}
		if err != nil {
			rollback(errBadReq)
			return
		}
		if part.FileName() == "" {
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 64<<10))
			continue
		}
		p, ok := u.Fields[part.FormName()]
		if !ok {
			rollback(errField)
			return
		}
		if len(saved) >= u.maxFiles() {
			rollback(errTooMany)
			return
		}
		maxBytes := p.resolved().MaxBytes
		data, err := io.ReadAll(io.LimitReader(part, maxBytes+1))
		if errors.As(err, &mbe) || int64(len(data)) > maxBytes {
			rollback(ErrTooLarge)
			return
		}
		if err != nil {
			rollback(errBadReq)
			return
		}
		m, err := u.Save(r.Context(), tenant, part.FormName(), part.FileName(), part.Header.Get("Content-Type"), data)
		if err != nil {
			rollback(err)
			return
		}
		saved = append(saved, m)
	}
	if len(saved) == 0 {
		writeErr(w, errBadReq)
		return
	}
	writeJSON(w, http.StatusCreated, map[string][]Media{"files": saved})
}

// DeleteHandler serves DELETE ?key=<key> for the request's tenant.
func (u *Uploader) DeleteHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.Header().Set("Allow", http.MethodDelete)
			writeErr(w, fail(http.StatusMethodNotAllowed, "method_not_allowed", "use DELETE"))
			return
		}
		tenant, err := u.tenant(r)
		if err == nil {
			err = u.Delete(r.Context(), tenant, r.URL.Query().Get("key"))
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// MemoryIndex is an in-process Index.
type MemoryIndex struct {
	mu sync.Mutex
	m  map[string]Media
}

func (x *MemoryIndex) ByHash(_ context.Context, tenant, sum string) (Media, bool, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, m := range x.m {
		if m.Tenant == tenant && m.SHA256 == sum {
			return m, true, nil
		}
	}
	return Media{}, false, nil
}

func (x *MemoryIndex) Put(_ context.Context, m Media) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil {
		x.m = map[string]Media{}
	}
	m.URL = ""
	x.m[m.Key] = m
	return nil
}

func (x *MemoryIndex) Remove(_ context.Context, _ string, key string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.m, key)
	return nil
}
