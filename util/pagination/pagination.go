// Package pagination provides transport- and storage-agnostic offset and
// cursor pagination types and helpers.
package pagination

import (
	"encoding/base64"
	"encoding/json"
	"errors"
)

const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// PageRequest holds normalized offset pagination parameters.
type PageRequest struct {
	Page  int `json:"page"`
	Limit int `json:"limit"`
}

// Normalize clamps Page >= 1 and Limit within [1, maxLimit].
func (r PageRequest) Normalize(defaultLimit, maxLimit int) PageRequest {
	if defaultLimit <= 0 {
		defaultLimit = DefaultLimit
	}
	if maxLimit <= 0 {
		maxLimit = MaxLimit
	}
	if r.Page < 1 {
		r.Page = 1
	}
	if r.Limit <= 0 {
		r.Limit = defaultLimit
	}
	if r.Limit > maxLimit {
		r.Limit = maxLimit
	}
	return r
}

// Offset returns the zero-based item offset for the request.
func (r PageRequest) Offset() int {
	p := r.Page
	if p < 1 {
		p = 1
	}
	return (p - 1) * r.Limit
}

// Page represents a single offset-paginated response slice.
type Page[T any] struct {
	Items      []T   `json:"items"`
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	Total      int64 `json:"total"`
	TotalPages int   `json:"total_pages"`
	HasNext    bool  `json:"has_next"`
	HasPrev    bool  `json:"has_prev"`
}

// NewPage builds a Page[T] computing TotalPages, HasNext, and HasPrev.
func NewPage[T any](items []T, req PageRequest, total int64) Page[T] {
	req = req.Normalize(DefaultLimit, MaxLimit)
	if items == nil {
		items = []T{}
	}
	totalPages := 0
	if total > 0 {
		totalPages = int((total + int64(req.Limit) - 1) / int64(req.Limit))
	}
	return Page[T]{
		Items:      items,
		Page:       req.Page,
		Limit:      req.Limit,
		Total:      total,
		TotalPages: totalPages,
		HasNext:    req.Page < totalPages,
		HasPrev:    req.Page > 1 && totalPages > 0,
	}
}

// CursorRequest holds cursor-based pagination parameters.
type CursorRequest struct {
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit"`
}

// Normalize clamps Limit within [1, maxLimit].
func (r CursorRequest) Normalize(defaultLimit, maxLimit int) CursorRequest {
	if defaultLimit <= 0 {
		defaultLimit = DefaultLimit
	}
	if maxLimit <= 0 {
		maxLimit = MaxLimit
	}
	if r.Limit <= 0 {
		r.Limit = defaultLimit
	}
	if r.Limit > maxLimit {
		r.Limit = maxLimit
	}
	return r
}

// CursorPage represents a cursor-paginated response slice.
type CursorPage[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
	Limit      int    `json:"limit"`
}

// EncodeCursor encodes an arbitrary cursor payload into an opaque URL-safe string.
func EncodeCursor(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// DecodeCursor decodes an opaque cursor produced by EncodeCursor into out.
func DecodeCursor(cursor string, out any) error {
	if cursor == "" {
		return errors.New("pagination: empty cursor")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
