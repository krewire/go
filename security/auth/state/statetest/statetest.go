// Package statetest provides the state.Store backends used by the shared
// behaviour tests: memory, SQLite, Redis and PostgreSQL.
//
// Redis tests use AUTH_TEST_REDIS_ADDR when set, otherwise a throwaway
// redis-server on a free local port when the binary is on PATH; PostgreSQL
// tests need AUTH_TEST_POSTGRES_DSN. Unavailable backends skip with a
// message. Packages that start redis-server call Stop from TestMain.
package statetest

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/state"

	_ "pkg.krewire.com/go/data/db/postgres" // pgx driver for the PostgreSQL backend
	_ "pkg.krewire.com/go/data/db/sqlite"   // sqlite driver for the SQLite backend
)

// Clock is a settable time source shared by a test and its stores.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock returns a clock set to a fixed instant.
func NewClock() *Clock { return &Clock{now: time.Unix(1_700_000_000, 0)} }

// Now returns the clock's time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Backend opens stores of one kind.
type Backend struct {
	Name string
	// Open returns a store on a fresh, empty namespace.
	Open func(t testing.TB) state.Store
	// Peer returns another independent handle (a second replica's
	// connection) on the namespace of the latest Open.
	Peer func(t testing.TB) state.Store
	// Advance moves the stores' time forward: a fake clock for memory and
	// SQL, real sleeping for Redis, whose TTLs run on the server.
	Advance func(t testing.TB, d time.Duration)
}

// Backends returns memory, SQLite, Redis and PostgreSQL backends.
func Backends() []Backend {
	return []Backend{Memory(), SQLite(), Redis(), Postgres()}
}

// Memory returns the in-process backend; Peer returns the same store,
// since memory state cannot be shared between processes.
func Memory() Backend {
	c := NewClock()
	var shared *state.Memory
	return Backend{
		Name: "memory",
		Open: func(testing.TB) state.Store {
			shared = state.NewMemory()
			shared.SetClock(c.Now)
			return shared
		},
		Peer:    func(testing.TB) state.Store { return shared },
		Advance: func(_ testing.TB, d time.Duration) { c.Advance(d) },
	}
}

// SQLite returns a backend on a temporary SQLite file; Peer opens a second
// *sql.DB on the same file.
func SQLite() Backend {
	c := NewClock()
	var path string
	open := func(t testing.TB) state.Store {
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return openSQL(t, db, "sqlite", c)
	}
	return Backend{
		Name: "sqlite",
		Open: func(t testing.TB) state.Store {
			path = filepath.Join(t.TempDir(), "state.db")
			return open(t)
		},
		Peer:    open,
		Advance: func(_ testing.TB, d time.Duration) { c.Advance(d) },
	}
}

func openSQL(t testing.TB, db *sql.DB, driver string, c *Clock) *state.SQL {
	s, err := state.NewSQL(db, driver)
	if err != nil {
		t.Fatal(err)
	}
	s.SetClock(c.Now)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

// Postgres returns a backend on AUTH_TEST_POSTGRES_DSN, one schema per
// Open; Peer opens a second pool on the same schema.
func Postgres() Backend {
	c := NewClock()
	var schema string
	n := 0
	open := func(t testing.TB) state.Store {
		dsn := os.Getenv("AUTH_TEST_POSTGRES_DSN")
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		db, err := sql.Open("pgx", dsn+sep+"search_path="+schema)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return openSQL(t, db, "pgx", c)
	}
	return Backend{
		Name: "postgres",
		Open: func(t testing.TB) state.Store {
			dsn := os.Getenv("AUTH_TEST_POSTGRES_DSN")
			if dsn == "" {
				t.Skip("PostgreSQL backend skipped: set AUTH_TEST_POSTGRES_DSN")
			}
			n++
			schema = fmt.Sprintf("state_test_%d_%d", time.Now().UnixNano(), n)
			admin, err := sql.Open("pgx", dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer admin.Close()
			if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if a, err := sql.Open("pgx", dsn); err == nil {
					_, _ = a.Exec("DROP SCHEMA " + schema + " CASCADE")
					_ = a.Close()
				}
			})
			return open(t)
		},
		Peer:    open,
		Advance: func(_ testing.TB, d time.Duration) { c.Advance(d) },
	}
}

// Redis returns a backend with a fresh key prefix per Open; Peer opens a
// second connection pool with the same prefix.
func Redis() Backend {
	var prefix, addr string
	n := 0
	open := func(t testing.TB) state.Store {
		r := state.NewRedis(state.RedisOptions{Addr: addr, KeyPrefix: prefix})
		t.Cleanup(func() { _ = r.Close() })
		return r
	}
	return Backend{
		Name: "redis",
		Open: func(t testing.TB) state.Store {
			addr = RedisAddr(t)
			n++
			prefix = fmt.Sprintf("test:%d:%d:", time.Now().UnixNano(), n)
			return open(t)
		},
		Peer:    open,
		Advance: func(_ testing.TB, d time.Duration) { time.Sleep(d) },
	}
}

var (
	redisOnce sync.Once
	redisAddr string
	redisSkip string
	redisCmd  *exec.Cmd
)

// RedisAddr returns a Redis server address or skips the test.
func RedisAddr(t testing.TB) string {
	t.Helper()
	if addr := os.Getenv("AUTH_TEST_REDIS_ADDR"); addr != "" {
		return addr
	}
	redisOnce.Do(startRedisServer)
	if redisSkip != "" {
		t.Skip(redisSkip)
	}
	return redisAddr
}

func startRedisServer() {
	bin, err := exec.LookPath("redis-server")
	if err != nil {
		redisSkip = "Redis backend skipped: set AUTH_TEST_REDIS_ADDR or install redis-server"
		return
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		redisSkip = "Redis backend skipped: " + err.Error()
		return
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	cmd := exec.Command(bin, "--port", fmt.Sprint(port), "--bind", "127.0.0.1", "--save", "", "--appendonly", "no")
	if err := cmd.Start(); err != nil {
		redisSkip = "Redis backend skipped: " + err.Error()
		return
	}
	redisCmd = cmd
	r := state.NewRedis(state.RedisOptions{Addr: addr})
	defer r.Close()
	for i := 0; i < 100; i++ {
		if r.Ping(context.Background()) == nil {
			redisAddr = addr
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	redisSkip = "Redis backend skipped: redis-server did not start"
}

// Stop terminates a redis-server started by RedisAddr.
func Stop() {
	if redisCmd != nil && redisCmd.Process != nil {
		_ = redisCmd.Process.Kill()
		_ = redisCmd.Wait()
	}
}
