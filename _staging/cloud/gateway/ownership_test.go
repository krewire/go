package gateway

import (
	"errors"
	"testing"
)

func TestRouter_RegisterOwnedRejectsOtherOwner(t *testing.T) {
	r := NewRouter("krewire.dev")
	defer r.Close()

	if err := r.RegisterOwned("prj_a", 20001, "shop.krewire.dev", "shop.example.com"); err != nil {
		t.Fatalf("first registration: %v", err)
	}
	// Same owner may move its routes (blue/green swap).
	if err := r.RegisterOwned("prj_a", 20002, "shop.krewire.dev", "shop.example.com"); err != nil {
		t.Fatalf("owner re-registration: %v", err)
	}
	// Another owner may not take either host, and nothing is changed.
	err := r.RegisterOwned("prj_b", 30001, "fresh.krewire.dev", "SHOP.krewire.dev")
	if !errors.Is(err, ErrHostOwned) {
		t.Fatalf("expected ErrHostOwned, got %v", err)
	}
	if r.ports["shop.krewire.dev"] != 20002 || r.Owner("shop.krewire.dev") != "prj_a" {
		t.Fatalf("route was modified by a rejected registration: port=%d owner=%q", r.ports["shop.krewire.dev"], r.Owner("shop.krewire.dev"))
	}
	if _, ok := r.ports["fresh.krewire.dev"]; ok {
		t.Fatal("a rejected registration must not register any host")
	}

	// Unowned hosts (plain Register) can be claimed; Unregister frees a host.
	r.Register("legacy.krewire.dev", 40001)
	if err := r.RegisterOwned("prj_b", 30001, "legacy.krewire.dev"); err != nil {
		t.Fatalf("claiming an unowned host: %v", err)
	}
	r.Unregister("shop.krewire.dev")
	if err := r.RegisterOwned("prj_b", 30001, "shop.krewire.dev"); err != nil {
		t.Fatalf("claiming an unregistered host: %v", err)
	}
	if err := r.RegisterOwned("", 1, "x.krewire.dev"); err == nil {
		t.Fatal("empty owner must be rejected")
	}
}
