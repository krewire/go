package router

import "testing"

func TestParamsTypedHelpers(t *testing.T) {
	p := Params{"id": "42", "big": "9000000000", "empty": ""}
	if p.Get("id") != "42" {
		t.Fatalf("Get = %q", p.Get("id"))
	}
	if p.Or("empty", "fallback") != "fallback" {
		t.Fatalf("Or = %q", p.Or("empty", "fallback"))
	}
	if n, ok := p.Int("id"); !ok || n != 42 {
		t.Fatalf("Int = (%d, %v)", n, ok)
	}
	if n, ok := p.Int64("big"); !ok || n != 9000000000 {
		t.Fatalf("Int64 = (%d, %v)", n, ok)
	}
}
