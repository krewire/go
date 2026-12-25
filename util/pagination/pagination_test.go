package pagination_test

import (
	"testing"

	"pkg.krewire.com/go/util/pagination"
)

func TestPageRequestAndNewPage(t *testing.T) {
	req := (pagination.PageRequest{Page: 0, Limit: 999}).Normalize(20, 50)
	if req.Page != 1 || req.Limit != 50 || req.Offset() != 0 {
		t.Fatalf("unexpected normalized request: %+v", req)
	}
	p := pagination.NewPage([]string{"a", "b"}, pagination.PageRequest{Page: 2, Limit: 2}, 5)
	if p.TotalPages != 3 || !p.HasNext || !p.HasPrev {
		t.Fatalf("unexpected page metadata: %+v", p)
	}
	empty := pagination.NewPage[string](nil, pagination.PageRequest{Page: 1, Limit: 10}, 0)
	if empty.Items == nil || len(empty.Items) != 0 || empty.HasNext || empty.HasPrev {
		t.Fatalf("unexpected empty page: %+v", empty)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	type pos struct {
		ID int64  `json:"id"`
		TS string `json:"ts"`
	}
	tok, err := pagination.EncodeCursor(pos{ID: 42, TS: "2026-12-26T00:00:00Z"})
	if err != nil || tok == "" {
		t.Fatalf("EncodeCursor: (%q, %v)", tok, err)
	}
	var got pos
	if err := pagination.DecodeCursor(tok, &got); err != nil {
		t.Fatalf("DecodeCursor: %v", err)
	}
	if got.ID != 42 || got.TS != "2026-12-26T00:00:00Z" {
		t.Fatalf("unexpected decoded cursor: %+v", got)
	}
	if err := pagination.DecodeCursor("", &got); err == nil {
		t.Fatal("expected error for empty cursor")
	}
}
