package app

import "testing"

func TestProvideValueAndMustResolve(t *testing.T) {
	c := NewContainer()
	type svc struct{ Name string }

	ProvideValue(c, &svc{Name: "mailer"})
	got := MustResolve[*svc](c)
	if got.Name != "mailer" {
		t.Fatalf("got = %+v", got)
	}
}
