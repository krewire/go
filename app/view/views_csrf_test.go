package view

import (
	"strings"
	"testing"
)

func TestInjectCSRF(t *testing.T) {
	in := `<form method="post" action="/tasks"><input name="title"></form><form method="get" action="/search"><input name="q"></form>`
	out := InjectCSRF(in, `tok"123`)
	wantField := `<input type="hidden" name="csrf_token" value="tok&#34;123">`
	if !strings.Contains(out, wantField) {
		t.Fatalf("expected injected field %q in %q", wantField, out)
	}
	if strings.Count(out, `name="csrf_token"`) != 1 {
		t.Fatalf("expected CSRF field only on POST form, got %q", out)
	}

	// Idempotent when already present.
	already := `<form method="POST" action="/tasks"><input type="hidden" name="csrf_token" value="existing"></form>`
	if got := InjectCSRF(already, "new"); got != already {
		t.Fatalf("expected existing csrf_token to be preserved, got %q", got)
	}

	// Empty token is a no-op.
	if got := InjectCSRF(in, ""); got != in {
		t.Fatalf("expected no change for empty token, got %q", got)
	}
}
