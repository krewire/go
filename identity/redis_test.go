package identity

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// mockRedisServer simulates a minimal in-memory Redis instance speaking RESP protocol.
type mockRedisServer struct {
	listener net.Listener
	mu       sync.Mutex
	data     map[string]string
	sets     map[string]map[string]struct{}
	quit     chan struct{}
}

func startMockRedis(t *testing.T) *mockRedisServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start mock redis: %v", err)
	}

	srv := &mockRedisServer{
		listener: l,
		data:     make(map[string]string),
		sets:     make(map[string]map[string]struct{}),
		quit:     make(chan struct{}),
	}

	go srv.serve()
	return srv
}

func (s *mockRedisServer) close() {
	close(s.quit)
	_ = s.listener.Close()
}

func (s *mockRedisServer) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *mockRedisServer) handleConn(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		if !strings.HasPrefix(line, "*") {
			continue
		}

		argCount, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
		var args []string
		for i := 0; i < argCount; i++ {
			lenLine, _ := reader.ReadString('\n')
			l, _ := strconv.Atoi(strings.TrimSpace(lenLine[1:]))
			buf := make([]byte, l)
			_, _ = io.ReadFull(reader, buf)
			_, _ = reader.ReadString('\n') // discard \r\n
			args = append(args, string(buf))
		}

		if len(args) == 0 {
			continue
		}

		cmd := strings.ToUpper(args[0])
		s.mu.Lock()
		switch cmd {
		case "SET":
			if len(args) >= 3 {
				s.data[args[1]] = args[2]
			}
			_, _ = conn.Write([]byte("+OK\r\n"))
		case "GET":
			val, ok := s.data[args[1]]
			if !ok {
				_, _ = conn.Write([]byte("$-1\r\n"))
			} else {
				_, _ = conn.Write([]byte(fmt.Sprintf("$%d\r\n%s\r\n", len(val), val)))
			}
		case "DEL":
			delete(s.data, args[1])
			delete(s.sets, args[1])
			_, _ = conn.Write([]byte(":1\r\n"))
		case "SADD":
			if len(args) >= 3 {
				set, ok := s.sets[args[1]]
				if !ok {
					set = make(map[string]struct{})
					s.sets[args[1]] = set
				}
				set[args[2]] = struct{}{}
			}
			_, _ = conn.Write([]byte(":1\r\n"))
		case "EXPIRE":
			_, _ = conn.Write([]byte(":1\r\n"))
		case "SMEMBERS":
			set := s.sets[args[1]]
			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("*%d\r\n", len(set)))
			for item := range set {
				sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(item), item))
			}
			_, _ = conn.Write([]byte(sb.String()))
		default:
			_, _ = conn.Write([]byte("+OK\r\n"))
		}
		s.mu.Unlock()
	}
}

func TestRedisSessionStore(t *testing.T) {
	mockRedis := startMockRedis(t)
	defer mockRedis.close()

	store := NewRedisSessionStore(RedisOptions{
		Addr: mockRedis.listener.Addr().String(),
	})

	ctx := context.Background()

	sess := &Session{
		ID:        "sess_redis_123",
		UserID:    "usr_456",
		TenantID:  "ten_789",
		Roles:     []string{"developer", "admin"},
		ExpiresAt: time.Now().Add(24 * time.Hour),
		IPAddress: "192.0.2.1",
	}

	// 1. Create session
	if err := store.Create(ctx, sess); err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	// 2. Get session
	retrieved, err := store.Get(ctx, sess.ID)
	if err != nil {
		t.Fatalf("failed to get session: %v", err)
	}
	if retrieved.UserID != sess.UserID {
		t.Errorf("expected user ID %s, got %s", sess.UserID, retrieved.UserID)
	}
	if retrieved.TenantID != sess.TenantID {
		t.Errorf("expected tenant ID %s, got %s", sess.TenantID, retrieved.TenantID)
	}

	// 3. Delete session
	if err := store.Delete(ctx, sess.ID); err != nil {
		t.Fatalf("failed to delete session: %v", err)
	}

	// 4. Get after delete -> error
	_, errAfterDelete := store.Get(ctx, sess.ID)
	if errAfterDelete == nil {
		t.Fatalf("expected error getting deleted session")
	}

	// 5. Test DeleteUserSessions
	sess2 := &Session{
		ID:        "sess_u_1",
		UserID:    "usr_bulk",
		TenantID:  "ten_bulk",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	sess3 := &Session{
		ID:        "sess_u_2",
		UserID:    "usr_bulk",
		TenantID:  "ten_bulk",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	_ = store.Create(ctx, sess2)
	_ = store.Create(ctx, sess3)

	if err := store.DeleteUserSessions(ctx, "usr_bulk"); err != nil {
		t.Fatalf("failed to delete user sessions: %v", err)
	}

	if _, err := store.Get(ctx, sess2.ID); err == nil {
		t.Errorf("expected sess2 to be deleted")
	}
	if _, err := store.Get(ctx, sess3.ID); err == nil {
		t.Errorf("expected sess3 to be deleted")
	}
}

func TestRedisSessionStore_StoresOnlyDigest(t *testing.T) {
	mockRedis := startMockRedis(t)
	defer mockRedis.close()
	store := NewRedisSessionStore(RedisOptions{Addr: mockRedis.listener.Addr().String()})
	ctx := context.Background()

	token := NewSessionID()
	if err := store.Create(ctx, &Session{ID: token, UserID: "usr_d", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	mockRedis.mu.Lock()
	for k, v := range mockRedis.data {
		if strings.Contains(k, token) || strings.Contains(v, token) {
			t.Errorf("raw session token stored in redis: %s", k)
		}
	}
	for k, members := range mockRedis.sets {
		if _, ok := members[token]; ok {
			t.Errorf("raw session token stored in set %s", k)
		}
	}
	mockRedis.mu.Unlock()

	got, err := store.Get(ctx, token)
	if err != nil || got.ID != token {
		t.Fatalf("lookup by token: %+v %v", got, err)
	}
	if err := store.DeleteUserSessions(ctx, "usr_d"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, token); err == nil {
		t.Fatal("expected session removed by DeleteUserSessions")
	}

	// Sessions written by earlier versions under the plaintext key still
	// resolve until they expire, and Delete removes them.
	legacy := NewSessionID()
	mockRedis.mu.Lock()
	mockRedis.data["sess:"+legacy] = fmt.Sprintf(`{"id":%q,"user_id":"usr_l","expires_at":%q}`, legacy, time.Now().Add(time.Hour).Format(time.RFC3339Nano))
	mockRedis.mu.Unlock()
	if _, err := store.Get(ctx, legacy); err != nil {
		t.Fatalf("legacy session lookup: %v", err)
	}
	if err := store.Delete(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, legacy); err == nil {
		t.Fatal("expected legacy session deleted")
	}
}
