package orm_test

import (
	"database/sql"
	"database/sql/driver"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/krewire/krewire/orm"
)

var regPaginateOnce sync.Once

type pageMockDriver struct {
	mu    sync.Mutex
	total int64
	items [][]driver.Value
}

func (d *pageMockDriver) Open(string) (driver.Conn, error) {
	return &pageMockConn{d: d}, nil
}

type pageMockConn struct{ d *pageMockDriver }

func (c *pageMockConn) Prepare(q string) (driver.Stmt, error) {
	return &pageMockStmt{d: c.d, q: q}, nil
}
func (c *pageMockConn) Close() error              { return nil }
func (c *pageMockConn) Begin() (driver.Tx, error) { return &mockTx{}, nil }

type pageMockStmt struct {
	d *pageMockDriver
	q string
}

func (s *pageMockStmt) Close() error  { return nil }
func (s *pageMockStmt) NumInput() int { return -1 }
func (s *pageMockStmt) Exec([]driver.Value) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}
func (s *pageMockStmt) Query([]driver.Value) (driver.Rows, error) {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	if strings.Contains(s.q, "COUNT(*)") {
		return &mockRows{
			cols: []string{"count"},
			rows: [][]driver.Value{{s.d.total}},
		}, nil
	}
	return &mockRows{
		cols: []string{"id", "name"},
		rows: s.d.items,
	}, nil
}

type pageItem struct {
	ID   int64  `orm:"primary_key;column:id"`
	Name string `orm:"column:name"`
}

func (pageItem) TableName() string { return "page_items" }

func TestPaginateAndCursorPaginate(t *testing.T) {
	drv := &pageMockDriver{
		total: 25,
		items: [][]driver.Value{
			{int64(1), "a"},
			{int64(2), "b"},
			{int64(3), "c"},
		},
	}
	regPaginateOnce.Do(func() {
		sql.Register("page_mock", drv)
	})

	sqlDB, err := sql.Open("page_mock", "")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqlDB.Close()

	db := orm.New(sqlDB, "sqlite")
	res, err := orm.Paginate[pageItem](db.Model(pageItem{}), 1, 10)
	if err != nil {
		t.Fatalf("Paginate: %v", err)
	}
	if res.Total != 25 || res.LastPage != 3 || !res.HasMore || len(res.Items) != 3 {
		t.Fatalf("unexpected PageResult: %+v", res)
	}

	cur, err := orm.CursorPaginate[pageItem](
		db.Model(pageItem{}),
		"id", "0", 2,
		func(it pageItem) string { return strconv.FormatInt(it.ID, 10) },
	)
	if err != nil {
		t.Fatalf("CursorPaginate: %v", err)
	}
	if !cur.HasMore || cur.NextCursor != "2" || len(cur.Items) != 2 {
		t.Fatalf("unexpected CursorPageResult: %+v", cur)
	}
}
