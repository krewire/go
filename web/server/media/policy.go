// Package media turns browser uploads into tenant-scoped objects in a
// storage.Store and serves them back safely. It validates every file against
// the bytes (http.DetectContentType and image decoding), never the filename;
// stores it under a random key <tenant>/<yyyy>/<mm>/<random>.<ext>; returns
// structured metadata (key, type, size, dimensions, SHA-256); and builds
// public URLs from storage configuration at render time. SVG is rejected
// unless a policy enables it. The package imports only the standard library,
// storage and sec.
package media

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"  // register GIF decoding
	_ "image/jpeg" // register JPEG decoding
	_ "image/png"  // register PNG decoding
	"mime"
	"net/http"
	"slices"
	"strings"
)

// Content types the package knows how to validate and serve.
const (
	TypeJPEG = "image/jpeg"
	TypePNG  = "image/png"
	TypeGIF  = "image/gif"
	TypeWebP = "image/webp"
	TypeSVG  = "image/svg+xml"
)

// extensions maps each servable type to the extension used in keys; the
// reverse lookup decides the Content-Type when serving.
var extensions = map[string]string{TypeJPEG: ".jpg", TypePNG: ".png", TypeGIF: ".gif", TypeWebP: ".webp", TypeSVG: ".svg"}

func typeForExt(ext string) (string, bool) {
	for t, e := range extensions {
		if e == ext {
			return t, true
		}
	}
	return "", false
}

// Policy limits one upload field.
type Policy struct {
	// MaxBytes is the largest accepted file (default 5 MiB).
	MaxBytes int64
	// Types is the allow-list of sniffed content types (default JPEG, PNG,
	// GIF and WebP). SVG is accepted only with AllowSVG.
	Types []string
	// MaxWidth and MaxHeight bound image dimensions (default 8192).
	MaxWidth, MaxHeight int
	// MaxPixels bounds width*height against decompression bombs (default
	// 40 megapixels).
	MaxPixels int64
	// AllowSVG accepts SVG that passes the strict checks in checkSVG; it is
	// then served as an attachment under a sandboxing CSP.
	AllowSVG bool
}

// DefaultPolicy is used for zero fields of a Policy.
var DefaultPolicy = Policy{MaxBytes: 5 << 20, Types: []string{TypeJPEG, TypePNG, TypeGIF, TypeWebP},
	MaxWidth: 8192, MaxHeight: 8192, MaxPixels: 40_000_000}

func (p Policy) resolved() Policy {
	d := DefaultPolicy
	if p.MaxBytes > 0 {
		d.MaxBytes = p.MaxBytes
	}
	if len(p.Types) > 0 {
		d.Types = p.Types
	}
	if p.MaxWidth > 0 {
		d.MaxWidth = p.MaxWidth
	}
	if p.MaxHeight > 0 {
		d.MaxHeight = p.MaxHeight
	}
	if p.MaxPixels > 0 {
		d.MaxPixels = p.MaxPixels
	}
	d.AllowSVG = p.AllowSVG
	return d
}

// Error is an upload rejection with a stable code. Messages never contain
// paths, keys of other tenants or configuration.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return "media: " + e.Code + ": " + e.Message }

func fail(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

var (
	ErrTooLarge       = fail(http.StatusRequestEntityTooLarge, "too_large", "file is larger than allowed")
	ErrTypeNotAllowed = fail(http.StatusUnsupportedMediaType, "type_not_allowed", "file type is not allowed")
	ErrTypeMismatch   = fail(http.StatusUnsupportedMediaType, "type_mismatch", "declared type does not match the file content")
	ErrInvalidImage   = fail(http.StatusUnprocessableEntity, "invalid_image", "file is not a valid image")
	ErrEmbeddedMarkup = fail(http.StatusUnprocessableEntity, "embedded_markup", "image contains markup or script")
	ErrDimensions     = fail(http.StatusUnprocessableEntity, "dimensions", "image dimensions exceed the limit")
	ErrUnsafeSVG      = fail(http.StatusUnprocessableEntity, "unsafe_svg", "svg contains scripts or external references")
)

func normalizeType(t string) string {
	mt, _, err := mime.ParseMediaType(t)
	if err != nil {
		return ""
	}
	switch mt {
	case "image/jpg", "image/pjpeg":
		return TypeJPEG
	}
	return mt
}

// markup that browsers or servers may execute when an image is misread as
// a document; checked across the whole file against polyglots.
var markers = [][]byte{[]byte("<script"), []byte("<html"), []byte("<body"), []byte("<iframe"), []byte("<!doctype"),
	[]byte("<?php"), []byte("<svg"), []byte("javascript:"), []byte("<object"), []byte("<embed")}

// Inspect validates data against the policy and the declared content type,
// returning the sniffed type and the image dimensions.
func Inspect(data []byte, declared string, p Policy) (contentType string, width, height int, err error) {
	p = p.resolved()
	if int64(len(data)) > p.MaxBytes {
		return "", 0, 0, ErrTooLarge
	}
	if len(data) == 0 {
		return "", 0, 0, ErrInvalidImage
	}
	ct := normalizeType(http.DetectContentType(data))
	if (ct == "text/xml" || ct == "text/plain") && isSVG(data) {
		ct = TypeSVG
	}
	allowed := slices.Contains(p.Types, ct) && ct != TypeSVG || ct == TypeSVG && p.AllowSVG
	if !allowed {
		return "", 0, 0, ErrTypeNotAllowed
	}
	if d := normalizeType(declared); d != "" && d != "application/octet-stream" && d != ct {
		return "", 0, 0, ErrTypeMismatch
	}
	if ct == TypeSVG {
		w, h, err := checkSVG(data)
		if err != nil {
			return "", 0, 0, err
		}
		return ct, w, h, checkDims(w, h, p)
	}
	lower := bytes.ToLower(data)
	for _, m := range markers {
		if bytes.Contains(lower, m) {
			return "", 0, 0, ErrEmbeddedMarkup
		}
	}
	var w, h int
	if ct == TypeWebP {
		if w, h, err = webpSize(data); err != nil {
			return "", 0, 0, err
		}
		return ct, w, h, checkDims(w, h, p)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != ct {
		return "", 0, 0, ErrInvalidImage
	}
	if err := checkDims(cfg.Width, cfg.Height, p); err != nil {
		return "", 0, 0, err
	}
	// A full decode proves the whole file is image data, not a header in
	// front of something else.
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return "", 0, 0, ErrInvalidImage
	}
	return ct, cfg.Width, cfg.Height, nil
}

func checkDims(w, h int, p Policy) error {
	if w <= 0 || h <= 0 {
		return ErrInvalidImage
	}
	if w > p.MaxWidth || h > p.MaxHeight || int64(w)*int64(h) > p.MaxPixels {
		return ErrDimensions
	}
	return nil
}

// webpSize reads the canvas size from a VP8, VP8L or VP8X header.
func webpSize(b []byte) (int, int, error) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, ErrInvalidImage
	}
	switch string(b[12:16]) {
	case "VP8 ":
		if b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, ErrInvalidImage
		}
		return int(binary.LittleEndian.Uint16(b[26:]) & 0x3fff), int(binary.LittleEndian.Uint16(b[28:]) & 0x3fff), nil
	case "VP8L":
		if b[20] != 0x2f {
			return 0, 0, ErrInvalidImage
		}
		v := binary.LittleEndian.Uint32(b[21:])
		return int(v&0x3fff) + 1, int(v>>14&0x3fff) + 1, nil
	case "VP8X":
		w := int(b[24]) | int(b[25])<<8 | int(b[26])<<16
		h := int(b[27]) | int(b[28])<<8 | int(b[29])<<16
		return w + 1, h + 1, nil
	}
	return 0, 0, ErrInvalidImage
}

// cleanName keeps the original filename as display metadata only: base
// name, no control characters, at most 255 bytes.
func cleanName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if len(name) > 255 {
		name = name[:255]
	}
	return name
}
