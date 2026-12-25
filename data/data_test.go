package data_test

import (
	"testing"

	"pkg.krewire.com/go/data"
)

func TestUnifiedData(t *testing.T) {
	type sample struct {
		data.BaseModel
		Name string `orm:"column:name"`
	}
	if data.NewQueryBuilder(nil) == nil {
		t.Fatal("expected non-nil QueryBuilder")
	}
	if repo := data.NewRepository[sample](nil, "samples"); repo == nil || repo.Table() != "samples" {
		t.Fatalf("unexpected repository: %+v", repo)
	}
}
