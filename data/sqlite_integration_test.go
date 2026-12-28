package data_test

import (
	"context"
	"database/sql"
	"errors"
	"pkg.krewire.com/go/data"
	_ "pkg.krewire.com/go/data/db/sqlite"
	"testing"
	"time"
)

type integrationAccount struct {
	ID        string     `orm:"column:id;pk"`
	Email     string     `orm:"column:email;unique"`
	Name      string     `orm:"column:name"`
	Balance   int64      `orm:"column:balance"`
	Tier      string     `orm:"column:tier"`
	CreatedAt time.Time  `orm:"column:created_at"`
	UpdatedAt time.Time  `orm:"column:updated_at"`
	DeletedAt *time.Time `orm:"column:deleted_at;soft_delete"`
}

func (integrationAccount) TableName() string { return "integration_accounts" }

func openIntegrationSQLite(t *testing.T) *data.DB {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", "file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	db := data.New(sqlDB, "sqlite")
	if err := db.AutoMigrate(context.Background(), &integrationAccount{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func TestORMIntegrationSQLite(t *testing.T) {
	db := openIntegrationSQLite(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// 1. Create & CreateMany
	a1 := &integrationAccount{ID: "acc_1", Email: "alice@krewire.com", Name: "Alice", Balance: 100, Tier: "free", CreatedAt: now, UpdatedAt: now}
	if _, err := data.For[integrationAccount](db).Create(a1); err != nil {
		t.Fatalf("Create: %v", err)
	}
	batch := []integrationAccount{
		{ID: "acc_2", Email: "bob@krewire.com", Name: "Bob", Balance: 250, Tier: "pro", CreatedAt: now, UpdatedAt: now},
		{ID: "acc_3", Email: "carol@krewire.com", Name: "Carol", Balance: 500, Tier: "team", CreatedAt: now, UpdatedAt: now},
		{ID: "acc_4", Email: "dave@krewire.com", Name: "Dave", Balance: 50, Tier: "free", CreatedAt: now, UpdatedAt: now},
	}
	if n, err := data.For[integrationAccount](db).CreateMany(batch); err != nil || n != 3 {
		t.Fatalf("CreateMany = (%d, %v), want (3, nil)", n, err)
	}

	// 2. FindUnique (hit & miss)
	got, err := data.For[integrationAccount](db).FindUnique("email", "alice@krewire.com")
	if err != nil || got.ID != "acc_1" {
		t.Fatalf("FindUnique = (%+v, %v)", got, err)
	}
	if _, err := data.For[integrationAccount](db).FindUnique("email", "missing@krewire.com"); err == nil {
		t.Fatal("expected error for missing FindUnique")
	}

	// 3. WhereNotIn, WhereBetween, WhereLike, WhereILike, Take, Skip
	notFree, err := data.For[integrationAccount](db).WhereNotIn("tier", "free").OrderBy("balance", "ASC").FindMany()
	if err != nil || len(notFree) != 2 || notFree[0].ID != "acc_2" {
		t.Fatalf("WhereNotIn = (%+v, %v)", notFree, err)
	}
	mid, err := data.For[integrationAccount](db).WhereBetween("balance", 100, 300).FindMany()
	if err != nil || len(mid) != 2 {
		t.Fatalf("WhereBetween = (%d, %v), want 2", len(mid), err)
	}
	liked, err := data.For[integrationAccount](db).WhereILike("name", "ali%").FindMany()
	if err != nil || len(liked) != 1 || liked[0].ID != "acc_1" {
		t.Fatalf("WhereILike = (%+v, %v)", liked, err)
	}
	paged, err := data.For[integrationAccount](db).OrderBy("balance", "ASC").Skip(1).Take(2).FindMany()
	if err != nil || len(paged) != 2 || paged[0].ID != "acc_1" {
		t.Fatalf("Skip/Take = (%+v, %v)", paged, err)
	}

	// 4. Aggregations: Sum, Avg, Min, Max
	sum, err := data.For[integrationAccount](db).Sum("balance")
	if err != nil || sum != 900 {
		t.Fatalf("Sum = (%v, %v), want 900", sum, err)
	}
	avg, err := data.For[integrationAccount](db).Avg("balance")
	if err != nil || avg != 225 {
		t.Fatalf("Avg = (%v, %v), want 225", avg, err)
	}
	minVal, err := data.For[integrationAccount](db).Min("balance")
	if err != nil || minVal == nil {
		t.Fatalf("Min = (%v, %v)", minVal, err)
	}
	maxVal, err := data.For[integrationAccount](db).Max("balance")
	if err != nil || maxVal == nil {
		t.Fatalf("Max = (%v, %v)", maxVal, err)
	}

	// 5. Partial map Update / UpdateMany + safety guard without WHERE
	if _, err := data.For[integrationAccount](db).UpdateMany(map[string]any{"tier": "enterprise"}); err == nil {
		t.Fatal("expected UpdateMany without WHERE to fail")
	}
	if n, err := data.For[integrationAccount](db).Where("tier", "=", "free").Update(map[string]any{"tier": "starter"}); err != nil || n != 2 {
		t.Fatalf("Update(map) = (%d, %v), want (2, nil)", n, err)
	}

	// 6. Atomic Increment & Decrement
	if _, err := data.For[integrationAccount](db).Where("id", "=", "acc_1").Increment("balance", 50); err != nil {
		t.Fatalf("Increment: %v", err)
	}
	if _, err := data.For[integrationAccount](db).Where("id", "=", "acc_1").Decrement("balance", 20); err != nil {
		t.Fatalf("Decrement: %v", err)
	}
	afterAdj, err := data.For[integrationAccount](db).Find("acc_1")
	if err != nil || afterAdj.Balance != 130 {
		t.Fatalf("after Increment/Decrement = (%+v, %v), want Balance=130", afterAdj, err)
	}

	// 7. Upsert
	up := &integrationAccount{ID: "acc_1", Email: "alice@krewire.com", Name: "Alice Updated", Balance: 999, Tier: "enterprise", CreatedAt: now, UpdatedAt: now}
	if _, err := data.For[integrationAccount](db).Upsert(up, []string{"id"}, []string{"name", "balance", "tier"}); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	afterUp, err := data.For[integrationAccount](db).Find("acc_1")
	if err != nil || afterUp.Name != "Alice Updated" || afterUp.Balance != 999 {
		t.Fatalf("after Upsert = (%+v, %v)", afterUp, err)
	}

	// 8. Soft delete via WHERE + Restore + safety guard without WHERE
	if _, err := data.For[integrationAccount](db).Delete(); err == nil {
		t.Fatal("expected unconditioned Delete() to fail")
	}
	if n, err := data.For[integrationAccount](db).Where("id", "=", "acc_4").Delete(); err != nil || n != 1 {
		t.Fatalf("Where Delete = (%d, %v), want (1, nil)", n, err)
	}
	activeCount, err := data.For[integrationAccount](db).Count()
	if err != nil || activeCount != 3 {
		t.Fatalf("active Count after soft delete = (%d, %v), want 3", activeCount, err)
	}
	if _, err := data.For[integrationAccount](db).Where("id", "=", "acc_4").Restore(); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	restoredCount, err := data.For[integrationAccount](db).Count()
	if err != nil || restoredCount != 4 {
		t.Fatalf("Count after Restore = (%d, %v), want 4", restoredCount, err)
	}

	// 9. Hard DeleteMany
	if n, err := data.For[integrationAccount](db).Where("id", "=", "acc_4").DeleteMany(); err != nil || n != 1 {
		t.Fatalf("DeleteMany = (%d, %v), want (1, nil)", n, err)
	}

	// 10. Nested Savepoint Transaction
	errBoom := errors.New("inner rollback")
	err = db.WithTransaction(ctx, func(txCtx context.Context) error {
		outer := &integrationAccount{ID: "acc_outer", Email: "outer@krewire.com", Name: "Outer", Balance: 10, Tier: "free", CreatedAt: now, UpdatedAt: now}
		if _, err := data.For[integrationAccount](db).WithContext(txCtx).Create(outer); err != nil {
			return err
		}
		_ = db.WithSavepointTransaction(txCtx, func(spCtx context.Context) error {
			inner := &integrationAccount{ID: "acc_inner", Email: "inner@krewire.com", Name: "Inner", Balance: 20, Tier: "free", CreatedAt: now, UpdatedAt: now}
			if _, err := data.For[integrationAccount](db).WithContext(spCtx).Create(inner); err != nil {
				return err
			}
			return errBoom
		})
		return nil
	})
	if err != nil {
		t.Fatalf("WithTransaction: %v", err)
	}
	if _, err := data.For[integrationAccount](db).Find("acc_outer"); err != nil {
		t.Fatalf("expected outer row committed: %v", err)
	}
	if _, err := data.For[integrationAccount](db).Find("acc_inner"); err == nil {
		t.Fatal("expected inner savepoint row rolled back")
	}
}
