package orm_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"sync"
	"testing"

	"github.com/krewire/krewire/orm"
)

var regTypedOnce sync.Once

func TestTypedQueryFor(t *testing.T) {
	drv := &pageMockDriver{
		total: 2,
		items: [][]driver.Value{
			{int64(1), "alpha"},
			{int64(2), "beta"},
		},
	}
	regTypedOnce.Do(func() {
		sql.Register("typed_mock", drv)
	})

	sqlDB, err := sql.Open("typed_mock", "")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqlDB.Close()

	db := orm.New(sqlDB, "sqlite")
	items, err := orm.For[pageItem](db).
		WithContext(context.Background()).
		Where("name", "!=", "").
		OrderBy("id", "ASC").
		Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(items) != 2 || items[0].Name != "alpha" || items[1].Name != "beta" {
		t.Fatalf("items = %+v", items)
	}

	first, err := orm.For[pageItem](db).First()
	if err != nil || first.Name != "alpha" {
		t.Fatalf("First = (%+v, %v)", first, err)
	}

	page, err := orm.For[pageItem](db).Paginate(1, 10)
	if err != nil || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("Paginate = (%+v, %v)", page, err)
	}
}
