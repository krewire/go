package data_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/app/data"
	_ "pkg.krewire.com/go/data/sqlite"
)

type User struct {
	ID    int64  `orm:"pk;auto"`
	Email string `orm:"column:email"`
	Name  string `orm:"column:name"`
}

func (User) TableName() string { return "users" }

func TestPrismaStyleORMAndLocalStorage(t *testing.T) {
	ctx := context.Background()

	db, err := data.OpenDatabase("sqlite://:memory:")
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(ctx, `CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT NOT NULL, name TEXT NOT NULL)`); err != nil {
		t.Fatalf("create table: %v", err)
	}

	users := data.Model[User](db)

	if _, err := users.Create(ctx, &User{Email: "alice@krewire.com", Name: "Alice"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	u, err := users.FindUnique(ctx, map[string]any{"email": "alice@krewire.com"})
	if err != nil || u.Name != "Alice" {
		t.Fatalf("FindUnique = (%+v, %v)", u, err)
	}

	u.Name = "Alice Updated"
	if _, err := users.Update(ctx, map[string]any{"email": "alice@krewire.com"}, &u); err != nil {
		t.Fatalf("Update: %v", err)
	}

	all, err := users.FindMany(ctx, data.FindArgs{Where: map[string]any{"name": "Alice Updated"}, Take: 10})
	if err != nil || len(all) != 1 {
		t.Fatalf("FindMany = (%d, %v)", len(all), err)
	}

	count, err := users.Count(ctx, nil)
	if err != nil || count != 1 {
		t.Fatalf("Count = (%d, %v)", count, err)
	}

	if _, err := users.Delete(ctx, map[string]any{"email": "alice@krewire.com"}); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	// Local Storage port
	st, err := data.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	if err := st.Put("hello.txt", []byte("world")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	raw, err := st.Get("hello.txt")
	if err != nil || string(raw) != "world" {
		t.Fatalf("Get = (%q, %v)", string(raw), err)
	}
}
