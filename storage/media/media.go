// Package media provides a reusable, security-hardened file upload, storage,
// listing, inline preview, download, and deletion module for Krewire web apps.
package media

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultMaxBytes is the default per-file upload limit (20 MiB).
const DefaultMaxBytes int64 = 20 << 20

var (
	// ErrInvalidID indicates a malformed or unsafe file identifier.
	ErrInvalidID = errors.New("media: invalid file id")
	// ErrNotFound indicates the requested file does not exist.
	ErrNotFound = errors.New("media: file not found")
	// ErrTooLarge indicates the uploaded file exceeds the configured limit.
	ErrTooLarge = errors.New("media: file exceeds maximum allowed size")
	// ErrInvalidURL indicates the remote URL is malformed or uses a disallowed scheme.
	ErrInvalidURL = errors.New("media: invalid url")
	// ErrBlockedURL indicates the remote URL resolves to a disallowed private/local address.
	ErrBlockedURL = errors.New("media: url target is blocked")
)

// FileInfo describes a stored media file.
type FileInfo struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	CreatedAt   time.Time `json:"created_at"`
	IsImage     bool      `json:"is_image"`
	IsVideo     bool      `json:"is_video"`
	Compressed  bool      `json:"compressed,omitempty"`
	URL         string    `json:"url"`
	DownloadURL string    `json:"download_url"`
}

// StoreOption configures a LocalStore.
type StoreOption func(*LocalStore)

// WithCompressor attaches a custom Compressor to LocalStore.
func WithCompressor(c Compressor) StoreOption {
	return func(s *LocalStore) {
		s.compressor = c
	}
}

// WithAutoCompress enables automatic WebP/WebM compression using ExecCompressor.
func WithAutoCompress(enabled bool) StoreOption {
	return func(s *LocalStore) {
		if enabled {
			s.compressor = NewExecCompressor(82)
		} else {
			s.compressor = nil
		}
	}
}

// LocalStore persists uploaded files under a single root directory with strict
// path-traversal protection.
type LocalStore struct {
	root       string
	compressor Compressor
}

// NewLocalStore creates a LocalStore rooted at rootDir, creating the directory
// if it does not already exist.
func NewLocalStore(rootDir string, opts ...StoreOption) (*LocalStore, error) {
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, err
	}
	s := &LocalStore{root: abs}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// Root returns the absolute storage directory path.
func (s *LocalStore) Root() string {
	return s.root
}

func (s *LocalStore) safePath(id string) (string, error) {
	if id == "" || strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) || strings.ContainsRune(id, 0) {
		return "", ErrInvalidID
	}
	if filepath.Base(id) != id {
		return "", ErrInvalidID
	}
	full := filepath.Join(s.root, id)
	rel, err := filepath.Rel(s.root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidID
	}
	return full, nil
}

// sanitizeFilename strips path separators and unsafe characters from an upload name.
func sanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" {
		return "file"
	}
	var b strings.Builder
	b.Grow(len(base))
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if out == "" {
		return "file"
	}
	if len(out) > 120 {
		ext := filepath.Ext(out)
		if len(ext) > 16 {
			ext = ""
		}
		out = out[:120-len(ext)] + ext
	}
	return out
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%06x", time.Now().UnixNano()&0xffffff)
	}
	return hex.EncodeToString(buf)
}

func detectType(filename string, head []byte) string {
	if len(head) > 0 {
		ct := http.DetectContentType(head)
		if ct != "application/octet-stream" {
			return ct
		}
	}
	if ext := filepath.Ext(filename); ext != "" {
		if ct := mime.TypeByExtension(ext); ct != "" {
			return ct
		}
	}
	return "application/octet-stream"
}

func displayNameFromID(id string) string {
	parts := strings.SplitN(id, "-", 3)
	if len(parts) == 3 && parts[2] != "" {
		return parts[2]
	}
	return id
}

func buildFileInfo(id string, size int64, modTime time.Time, contentType string) FileInfo {
	name := displayNameFromID(id)
	return FileInfo{
		ID:          id,
		Name:        name,
		ContentType: contentType,
		Size:        size,
		CreatedAt:   modTime.UTC(),
		IsImage:     strings.HasPrefix(contentType, "image/"),
		IsVideo:     strings.HasPrefix(contentType, "video/"),
	}
}

// Save stores the stream from r under a unique, sanitized ID while enforcing maxBytes.
func (s *LocalStore) Save(filename string, r io.Reader, maxBytes int64) (FileInfo, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	safeName := sanitizeFilename(filename)
	id := fmt.Sprintf("%d-%s-%s", time.Now().UnixMilli(), randomHex(3), safeName)
	dst, err := s.safePath(id)
	if err != nil {
		return FileInfo{}, err
	}

	tmp, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return FileInfo{}, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	head := make([]byte, 512)
	hn, herr := io.ReadFull(r, head)
	if herr != nil && herr != io.EOF && herr != io.ErrUnexpectedEOF {
		return FileInfo{}, herr
	}
	head = head[:hn]

	limited := io.LimitReader(io.MultiReader(bytes.NewReader(head), r), maxBytes+1)
	written, err := io.Copy(tmp, limited)
	if err != nil {
		return FileInfo{}, err
	}
	if written > maxBytes {
		return FileInfo{}, ErrTooLarge
	}
	if err := tmp.Close(); err != nil {
		return FileInfo{}, err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return FileInfo{}, err
	}
	cleanup = false

	fi, err := os.Stat(dst)
	if err != nil {
		return FileInfo{}, err
	}
	ct := detectType(safeName, head)
	compressed := false
	if s.compressor != nil {
		if cPath, newExt, newCT, cerr := s.compressor.Compress(context.Background(), dst, ct); cerr == nil && cPath != "" && newExt != "" {
			newID := strings.TrimSuffix(id, filepath.Ext(id)) + newExt
			if newDst, perr := s.safePath(newID); perr == nil {
				if rerr := os.Rename(cPath, newDst); rerr == nil {
					if newDst != dst {
						_ = os.Remove(dst)
					}
					dst = newDst
					id = newID
					ct = newCT
					compressed = true
					if nfi, serr := os.Stat(dst); serr == nil {
						fi = nfi
					}
				}
			}
		}
	}
	info := buildFileInfo(id, fi.Size(), fi.ModTime(), ct)
	info.Compressed = compressed
	return info, nil
}

// List returns metadata for all stored files, sorted newest-first.
func (s *LocalStore) List() ([]FileInfo, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, err
	}
	files := make([]FileInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		id := entry.Name()
		full, err := s.safePath(id)
		if err != nil {
			continue
		}
		var head []byte
		if f, err := os.Open(full); err == nil {
			buf := make([]byte, 512)
			n, _ := f.Read(buf)
			head = buf[:n]
			_ = f.Close()
		}
		ct := detectType(id, head)
		files = append(files, buildFileInfo(id, info.Size(), info.ModTime(), ct))
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].CreatedAt.Equal(files[j].CreatedAt) {
			return files[i].ID > files[j].ID
		}
		return files[i].CreatedAt.After(files[j].CreatedAt)
	})
	return files, nil
}

// Open opens a stored file by ID and returns its handle and metadata.
func (s *LocalStore) Open(id string) (*os.File, FileInfo, error) {
	full, err := s.safePath(id)
	if err != nil {
		return nil, FileInfo{}, err
	}
	f, err := os.Open(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, FileInfo{}, ErrNotFound
		}
		return nil, FileInfo{}, err
	}
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		_ = f.Close()
		return nil, FileInfo{}, ErrNotFound
	}
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, FileInfo{}, err
	}
	ct := detectType(id, buf[:n])
	return f, buildFileInfo(id, fi.Size(), fi.ModTime(), ct), nil
}

// Delete removes a stored file by ID.
func (s *LocalStore) Delete(id string) error {
	full, err := s.safePath(id)
	if err != nil {
		return err
	}
	err = os.Remove(full)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	return err
}

func validateRemoteURL(rawURL string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrInvalidURL
	}
	if allowPrivate {
		return u, nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return nil, ErrBlockedURL
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, ErrBlockedURL
		}
		return u, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, ErrBlockedURL
		}
	}
	return u, nil
}

// SaveFromURL downloads a remote HTTP(S) resource with SSRF protection and saves it.
func (s *LocalStore) SaveFromURL(ctx context.Context, rawURL string, maxBytes int64, client *http.Client, allowPrivate bool) (FileInfo, error) {
	u, err := validateRemoteURL(rawURL, allowPrivate)
	if err != nil {
		return FileInfo{}, err
	}
	if client == nil {
		client = &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return ErrBlockedURL
				}
				_, err := validateRemoteURL(req.URL.String(), allowPrivate)
				return err
			},
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return FileInfo{}, ErrInvalidURL
	}
	resp, err := client.Do(req)
	if err != nil {
		return FileInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return FileInfo{}, fmt.Errorf("media: remote server returned status %d", resp.StatusCode)
	}
	filename := path.Base(u.Path)
	if filename == "" || filename == "/" || filename == "." {
		filename = "remote-file"
	}
	return s.Save(filename, resp.Body, maxBytes)
}

// Option configures a Handler.
type Option func(*Handler)

// WithBaseURL sets the URL prefix used to populate FileInfo URL and DownloadURL.
func WithBaseURL(prefix string) Option {
	return func(h *Handler) {
		h.baseURL = strings.TrimRight(prefix, "/")
	}
}

// WithMaxBytes overrides the maximum upload size per file in bytes.
func WithMaxBytes(n int64) Option {
	return func(h *Handler) {
		if n > 0 {
			h.maxBytes = n
		}
	}
}

// WithHTTPClient sets a custom HTTP client used by HandleImportURL.
func WithHTTPClient(c *http.Client) Option {
	return func(h *Handler) {
		if c != nil {
			h.client = c
		}
	}
}

// WithAllowPrivateURLs allows importing from loopback/private IPs (for testing only).
func WithAllowPrivateURLs(allow bool) Option {
	return func(h *Handler) {
		h.allowPrivate = allow
	}
}

// Handler exposes HTTP endpoints for listing, uploading, downloading, and deleting files.
type Handler struct {
	store        *LocalStore
	baseURL      string
	maxBytes     int64
	client       *http.Client
	allowPrivate bool
}

// NewHandler creates a Handler backed by store.
func NewHandler(store *LocalStore, opts ...Option) *Handler {
	h := &Handler{
		store:    store,
		baseURL:  "/api/media",
		maxBytes: DefaultMaxBytes,
		client:   &http.Client{Timeout: 15 * time.Second},
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

func (h *Handler) decorate(info FileInfo) FileInfo {
	if h.baseURL != "" {
		info.URL = h.baseURL + "/" + info.ID
		info.DownloadURL = info.URL + "?download=1"
	}
	return info
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// HandleList serves GET requests returning {"files": [...]}.
func (h *Handler) HandleList(w http.ResponseWriter, _ *http.Request) {
	files, err := h.store.List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list files"})
		return
	}
	for i := range files {
		files[i] = h.decorate(files[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

// HandleUpload serves multipart POST requests with a "file" field.
func (h *Handler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBytes+(1<<20))
	if err := r.ParseMultipartForm(h.maxBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart form"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing file field"})
		return
	}
	defer file.Close()

	info, err := h.store.Save(header.Filename, file, h.maxBytes)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file too large"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save file"})
		return
	}
	writeJSON(w, http.StatusCreated, h.decorate(info))
}

// HandleDownload streams a stored file by ID. Images default to inline preview;
// passing ?download=1 (or any non-image) sends Content-Disposition: attachment.
func (h *Handler) HandleDownload(w http.ResponseWriter, r *http.Request, id string) {
	f, info, err := h.store.Open(id)
	if err != nil {
		if errors.Is(err, ErrInvalidID) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid file id"})
			return
		}
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to open file"})
		return
	}
	defer f.Close()

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", info.ContentType)
	if r.URL.Query().Get("download") == "1" || !info.IsImage {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, info.Name))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, info.Name))
	}
	http.ServeContent(w, r, info.Name, info.CreatedAt, f)
}

// HandleDelete deletes a stored file by ID and returns 204 No Content.
func (h *Handler) HandleDelete(w http.ResponseWriter, _ *http.Request, id string) {
	if err := h.store.Delete(id); err != nil {
		if errors.Is(err, ErrInvalidID) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid file id"})
			return
		}
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to delete file"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleImportURL imports a file from a remote HTTP(S) URL.
// Accepts JSON {"url": "..."} or form-encoded "url".
func (h *Handler) HandleImportURL(w http.ResponseWriter, r *http.Request) {
	var rawURL string
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		var body struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
			return
		}
		rawURL = body.URL
	} else {
		_ = r.ParseForm()
		rawURL = r.FormValue("url")
	}
	if strings.TrimSpace(rawURL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing url"})
		return
	}

	info, err := h.store.SaveFromURL(r.Context(), rawURL, h.maxBytes, h.client, h.allowPrivate)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidURL), errors.Is(err, ErrBlockedURL):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		case errors.Is(err, ErrTooLarge):
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "file too large"})
		default:
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to fetch remote url"})
		}
		return
	}
	writeJSON(w, http.StatusCreated, h.decorate(info))
}
