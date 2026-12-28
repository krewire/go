package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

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
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "private, no-store")
	}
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
