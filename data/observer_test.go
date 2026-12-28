package data_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"pkg.krewire.com/go/data"
	_ "pkg.krewire.com/go/data/db/sqlite"
)

type observedItem struct {
	data.BaseEntity
	Title string `orm:"column:title"`
}

func (observedItem) TableName() string { return "observed_items" }

type recordingObserver struct {
	data.BaseObserver
	events []string
}

func (o *recordingObserver) Saving(_ context.Context, _ any) error {
	o.events = append(o.events, "saving")
	return nil
}
func (o *recordingObserver) Creating(_ context.Context, _ any) error {
	o.events = append(o.events, "creating")
	return nil
}
func (o *recordingObserver) Created(_ context.Context, _ any) error {
	o.events = append(o.events, "created")
	return nil
}
func (o *recordingObserver) Saved(_ context.Context, _ any) error {
	o.events = append(o.events, "saved")
	return nil
}
func (o *recordingObserver) Updating(_ context.Context, _ any) error {
	o.events = append(o.events, "updating")
	return nil
}
func (o *recordingObserver) Updated(_ context.Context, _ any) error {
	o.events = append(o.events, "updated")
	return nil
}
func (o *recordingObserver) Deleting(_ context.Context, _ any) error {
	o.events = append(o.events, "deleting")
	return nil
}
func (o *recordingObserver) Deleted(_ context.Context, _ any) error {
	o.events = append(o.events, "deleted")
	return nil
}

func TestDatabaseObserverLifecycle(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqlDB.Close()

	var db data.Database = data.New(sqlDB, "sqlite")
	rawDB := db.(*data.Db)

	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE observed_items (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`); err != nil {
		t.Fatalf("create table: %v", err)
	}

	obs := &recordingObserver{}
	rawDB.Observe(&observedItem{}, obs)

	item := &observedItem{Title: "First"}
	var ent data.TableEntity = item
	if ent.TableName() != "observed_items" {
		t.Fatalf("TableName() = %q", ent.TableName())
	}

	if _, err := db.Model(item).Insert(item); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if ent.EntityID() == int64(0) {
		t.Fatal("expected EntityID to be populated after insert")
	}

	item.Title = "Updated"
	if _, err := db.Model(item).Update(item); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, err := db.Model(item).Delete(item); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	want := []string{
		"saving", "creating", "created", "saved",
		"saving", "updating", "updated", "saved",
		"deleting", "deleted",
	}
	if !slices.Equal(obs.events, want) {
		t.Fatalf("observer events = %v, want %v", obs.events, want)
	}
}
