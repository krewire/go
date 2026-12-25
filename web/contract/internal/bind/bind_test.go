package bind

import (
	"reflect"
	"testing"
)

func TestFieldsSetFormatAndPathParams(t *testing.T) {
	type base struct {
		Trace string `header:"X-Trace-Id"`
	}
	type req struct {
		base
		ID     int64    `path:"id"`
		Tags   []string `query:"tag"`
		Active bool     `query:"active"`
		Score  float64  `query:"score"`
		Skip   string   `json:"skip"`
		Ignore string   `query:"-"`
	}

	rt := reflect.TypeOf(&req{})
	fields := Fields(rt)
	if len(fields) != 5 {
		t.Fatalf("Fields len = %d, want 5: %+v", len(fields), fields)
	}
	if !IsLocated(fields[1].Struct) {
		t.Fatal("expected path-tagged field to be located")
	}

	var dst req
	rv := reflect.ValueOf(&dst).Elem()
	if err := Set(rv.FieldByIndex(fields[1].Index), []string{"42"}); err != nil {
		t.Fatalf("Set int: %v", err)
	}
	if err := Set(rv.FieldByIndex(fields[2].Index), []string{"go", "krewire"}); err != nil {
		t.Fatalf("Set slice: %v", err)
	}
	if err := Set(rv.FieldByIndex(fields[3].Index), []string{"true"}); err != nil {
		t.Fatalf("Set bool: %v", err)
	}
	if err := Set(rv.FieldByIndex(fields[4].Index), []string{"9.5"}); err != nil {
		t.Fatalf("Set float: %v", err)
	}
	if dst.ID != 42 || len(dst.Tags) != 2 || !dst.Active || dst.Score != 9.5 {
		t.Fatalf("unexpected decoded struct: %+v", dst)
	}
	if got := Format(rv.FieldByIndex(fields[1].Index)); len(got) != 1 || got[0] != "42" {
		t.Fatalf("Format int = %v", got)
	}
	if err := Set(rv.FieldByIndex(fields[1].Index), []string{"not-an-int"}); err == nil {
		t.Fatal("expected error for invalid integer")
	}

	params := PathParams("/orgs/{org}/todos/{id}")
	if len(params) != 2 || params[0] != "org" || params[1] != "id" {
		t.Fatalf("PathParams = %v", params)
	}
}
