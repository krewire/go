package data_test

import (
	"testing"

	"pkg.krewire.com/go/data"
)

func TestUnifiedData(t *testing.T) {
	if data.NewQueryBuilder(nil) == nil {
		t.Fatal("expected non-nil QueryBuilder")
	}
}
