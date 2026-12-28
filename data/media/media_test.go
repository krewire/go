package media

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func uploadRequest(t *testing.T, field, filename string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/admin/media", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestMediaLifecycle(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(store, WithBaseURL("/api/admin/media"), WithMaxBytes(1024))

	// Minimal valid PNG header
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	upRec := httptest.NewRecorder()
	h.HandleUpload(upRec, uploadRequest(t, "file", "logo.png", png))
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, body = %s", upRec.Code, upRec.Body.String())
	}

	var uploaded FileInfo
	if err := json.Unmarshal(upRec.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	if !uploaded.IsImage || uploaded.Name != "logo.png" || !strings.HasPrefix(uploaded.URL, "/api/admin/media/") {
		t.Fatalf("unexpected FileInfo: %+v", uploaded)
	}

	// List
	listRec := httptest.NewRecorder()
	h.HandleList(listRec, httptest.NewRequest(http.MethodGet, "/api/admin/media", nil))
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), uploaded.ID) {
		t.Fatalf("list status = %d, body = %s", listRec.Code, listRec.Body.String())
	}

	// Inline preview
	prevRec := httptest.NewRecorder()
	h.HandleDownload(prevRec, httptest.NewRequest(http.MethodGet, uploaded.URL, nil), uploaded.ID)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview status = %d", prevRec.Code)
	}
	if !strings.HasPrefix(prevRec.Header().Get("Content-Disposition"), "inline;") {
		t.Fatalf("expected inline Content-Disposition, got %q", prevRec.Header().Get("Content-Disposition"))
	}
	if prevRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header")
	}
	if cc := prevRec.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("expected default private, no-store Cache-Control, got %q", cc)
	}

	// Forced download
	dlRec := httptest.NewRecorder()
	h.HandleDownload(dlRec, httptest.NewRequest(http.MethodGet, uploaded.DownloadURL, nil), uploaded.ID)
	if dlRec.Code != http.StatusOK || !strings.HasPrefix(dlRec.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected attachment download, status=%d disp=%q", dlRec.Code, dlRec.Header().Get("Content-Disposition"))
	}

	// Max size enforcement
	bigRec := httptest.NewRecorder()
	h.HandleUpload(bigRec, uploadRequest(t, "file", "big.txt", bytes.Repeat([]byte("a"), 2048)))
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized upload, got %d", bigRec.Code)
	}

	// Path traversal rejection
	if _, _, err := store.Open("../etc/passwd"); err != ErrInvalidID {
		t.Fatalf("expected ErrInvalidID for traversal, got %v", err)
	}
	travRec := httptest.NewRecorder()
	h.HandleDownload(travRec, httptest.NewRequest(http.MethodGet, "/api/admin/media/bad", nil), "../etc/passwd")
	if travRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal id, got %d", travRec.Code)
	}

	// Delete
	delRec := httptest.NewRecorder()
	h.HandleDelete(delRec, httptest.NewRequest(http.MethodDelete, uploaded.URL, nil), uploaded.ID)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d", delRec.Code)
	}
}

func TestMediaImportURL(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// SSRF protection (default allowPrivate=false)
	strict := NewHandler(store, WithBaseURL("/api/admin/media"))
	for _, bad := range []string{"http://127.0.0.1/x.png", "http://169.254.169.254/latest", "file:///etc/passwd"} {
		body, _ := json.Marshal(map[string]string{"url": bad})
		req := httptest.NewRequest(http.MethodPost, "/api/admin/media/import", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		strict.HandleImportURL(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for blocked URL %q, got %d (%s)", bad, rec.Code, rec.Body.String())
		}
	}

	// Valid import from httptest server (allowPrivate=true for test)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d})
	}))
	defer srv.Close()

	h := NewHandler(store, WithBaseURL("/api/admin/media"), WithAllowPrivateURLs(true))
	body, _ := json.Marshal(map[string]string{"url": srv.URL + "/banner.png"})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/media/import", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.HandleImportURL(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("import status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var info FileInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if !info.IsImage || info.Name != "banner.png" {
		t.Fatalf("unexpected imported FileInfo: %+v", info)
	}
}
