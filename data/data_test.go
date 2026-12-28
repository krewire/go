package data_test

import (
	"testing"

	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/repository"
)

func TestUnifiedData(t *testing.T) {
	type sample struct {
		data.BaseModel
		Name string `orm:"column:name"`
	}
	if data.NewQueryBuilder(nil) == nil {
		t.Fatal("expected non-nil QueryBuilder")
	}
	if repo := repository.New[sample](nil, "samples"); repo == nil || repo.Table() != "samples" {
		t.Fatalf("unexpected repository: %+v", repo)
	}
}
