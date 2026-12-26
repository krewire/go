package data_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/app/data"
	_ "pkg.krewire.com/go/data/db/sqlite"
)

type contractTask struct {
	data.BaseEntity
	Title string `orm:"column:title"`
}

func (contractTask) TableName() string { return "contract_tasks" }

func TestDataContractsAndRepository(t *testing.T) {
	c := data.NewMemoryCache()
	if c == nil {
		t.Fatal("expected non-nil memory cache")
	}

	rawDB, err := data.OpenDatabase("sqlite://:memory:")
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	defer rawDB.Close()

	var ormDB data.Database = rawDB
	ctx := context.Background()
	if _, err := ormDB.Exec(ctx, `CREATE TABLE contract_tasks (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`); err != nil {
		t.Fatalf("create table: %v", err)
	}

	var repo data.Repository[contractTask] = data.NewRepository[contractTask](rawDB)
	task := &contractTask{Title: "Ship contracts"}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatalf("repo.Create: %v", err)
	}
	if task.EntityID() == int64(0) {
		t.Fatal("expected EntityID populated")
	}
	found, err := repo.FindByID(ctx, task.ID)
	if err != nil || found.Title != "Ship contracts" {
		t.Fatalf("repo.FindByID = (%+v, %v)", found, err)
	}
}
