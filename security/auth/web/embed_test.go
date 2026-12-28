package web

import (
	"io/fs"
	"testing"
)

func TestWebFSContainsLayoutsAndPages(t *testing.T) {
	for _, dir := range []string{"layouts", "pages", "public"} {
		entries, err := fs.ReadDir(WebFS, dir)
		if err != nil {
			t.Fatalf("ReadDir(%q): %v", dir, err)
		}
		if len(entries) == 0 {
			t.Fatalf("expected embedded files in %q", dir)
		}
	}
}
