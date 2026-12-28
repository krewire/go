package id_test

import (
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/util/id"
)

func TestUUIDv4AndV7(t *testing.T) {
	v4 := id.NewUUIDv4()
	if !id.IsUUID(v4) || v4[14] != '4' {
		t.Fatalf("invalid UUIDv4: %q", v4)
	}
	t1 := time.UnixMilli(1700000000000)
	t2 := time.UnixMilli(1700000005000)
	a := id.NewUUIDv7At(t1)
	b := id.NewUUIDv7At(t2)
	if !id.IsUUID(a) || a[14] != '7' || !id.IsUUID(b) || b[14] != '7' {
		t.Fatalf("invalid UUIDv7: a=%q b=%q", a, b)
	}
	if !(a < b) {
		t.Fatalf("expected UUIDv7 time ordering: %q < %q", a, b)
	}
	if id.IsUUID("not-a-uuid") {
		t.Fatal("expected IsUUID to reject invalid string")
	}
}

func TestULIDAndPrefixed(t *testing.T) {
	t1 := time.UnixMilli(1700000000000)
	t2 := time.UnixMilli(1700000010000)
	u1 := id.NewULIDAt(t1)
	u2 := id.NewULIDAt(t2)
	if !id.IsULID(u1) || !id.IsULID(u2) {
		t.Fatalf("invalid ULID: u1=%q u2=%q", u1, u2)
	}
	if !(u1 < u2) {
		t.Fatalf("expected ULID time ordering: %q < %q", u1, u2)
	}
	if id.IsULID("TOO-SHORT") {
		t.Fatal("expected IsULID to reject short string")
	}

	p := id.Prefixed("ord", 8)
	if !strings.HasPrefix(p, "ord_") || len(p) != len("ord_")+16 {
		t.Fatalf("unexpected prefixed ID: %q", p)
	}
}
