package identity

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/pkg/errs"
)

// RedisOptions configures the Redis connection for session storage.
type RedisOptions struct {
	Addr        string        // e.g. "127.0.0.1:6379"
	Password    string        // optional AUTH password
	DB          int           // default 0
	DialTimeout time.Duration // default 2s
	KeyPrefix   string        // default "sess:"
}

// RedisSessionStore implements SessionStore using a standard RESP client over TCP.
type RedisSessionStore struct {
	addr        string
	password    string
	db          int
	dialTimeout time.Duration
	keyPrefix   string
	mu          sync.Mutex
}

// NewRedisSessionStore initializes a Redis-backed session store.
func NewRedisSessionStore(opts RedisOptions) *RedisSessionStore {
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:6379"
	}
	if opts.DialTimeout <= 0 {
		opts.DialTimeout = 2 * time.Second
	}
	if opts.KeyPrefix == "" {
		opts.KeyPrefix = "sess:"
	}
	return &RedisSessionStore{
		addr:        opts.Addr,
		password:    opts.Password,
		db:          opts.DB,
		dialTimeout: opts.DialTimeout,
		keyPrefix:   opts.KeyPrefix,
	}
}

func (r *RedisSessionStore) dial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: r.dialTimeout}
	conn, err := d.DialContext(ctx, "tcp", r.addr)
	if err != nil {
		return nil, fmt.Errorf("redis dial %s: %w", r.addr, err)
	}

	// Authenticate if password provided
	if r.password != "" {
		if err := r.execSimple(conn, "AUTH", r.password); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("redis auth: %w", err)
		}
	}

	// Select DB if non-zero
	if r.db > 0 {
		if err := r.execSimple(conn, "SELECT", strconv.Itoa(r.db)); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("redis select: %w", err)
		}
	}

	return conn, nil
}

// execSimple sends a command and expects an "+OK" or simple status response.
func (r *RedisSessionStore) execSimple(conn net.Conn, args ...string) error {
	if err := writeRESPCommand(conn, args...); err != nil {
		return err
	}
	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	if strings.HasPrefix(line, "-") {
		return fmt.Errorf("redis error: %s", strings.TrimSpace(line[1:]))
	}
	return nil
}

// Create stores a session with TTL matching its expiration.
func (r *RedisSessionStore) Create(ctx context.Context, session *Session) error {
	if session.ID == "" {
		session.ID = NewSessionID()
	}

	// Neither the key nor the stored payload carries the raw token.
	stored := *session
	stored.ID = HashSessionID(session.ID)
	data, err := json.Marshal(&stored)
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}

	ttlSeconds := int64(time.Until(session.ExpiresAt).Seconds())
	if ttlSeconds <= 0 {
		ttlSeconds = 1
	}

	conn, err := r.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	key := r.keyPrefix + stored.ID
	userSetKey := r.keyPrefix + "user:" + session.UserID

	// SET sess:<id> <json> EX <ttl>
	if err := writeRESPCommand(conn, "SET", key, string(data), "EX", strconv.FormatInt(ttlSeconds, 10)); err != nil {
		return err
	}
	reader := bufio.NewReader(conn)
	resp, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(resp, "+OK") {
		return fmt.Errorf("redis set session failed: %v %s", err, resp)
	}

	// SADD sess:user:<userID> <sessionID>
	if session.UserID != "" {
		_ = writeRESPCommand(conn, "SADD", userSetKey, stored.ID)
		_, _ = reader.ReadString('\n')
		_ = writeRESPCommand(conn, "EXPIRE", userSetKey, strconv.FormatInt(ttlSeconds, 10))
		_, _ = reader.ReadString('\n')
	}

	return nil
}

// Get retrieves and unmarshals a session from Redis. Sessions written by
// earlier versions under the plaintext key are still found until they
// expire.
func (r *RedisSessionStore) Get(ctx context.Context, sessionID string) (*Session, error) {
	sess, err := r.getKey(ctx, r.keyPrefix+HashSessionID(sessionID))
	if err == errRedisNil {
		sess, err = r.getKey(ctx, r.keyPrefix+sessionID)
	}
	if err == errRedisNil {
		return nil, errs.FailureError("identity: session not found or expired")
	}
	if err != nil {
		return nil, err
	}
	sess.ID = sessionID
	if sess.IsExpired() {
		_ = r.Delete(ctx, sessionID)
		return nil, errs.FailureError("identity: session expired")
	}
	return sess, nil
}

var errRedisNil = errors.New("redis: nil")

func (r *RedisSessionStore) getKey(ctx context.Context, key string) (*Session, error) {
	conn, err := r.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if err := writeRESPCommand(conn, "GET", key); err != nil {
		return nil, err
	}

	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}

	// Redis returns "$-1\r\n" for nil keys
	if strings.HasPrefix(line, "$-1") {
		return nil, errRedisNil
	}

	if !strings.HasPrefix(line, "$") {
		return nil, fmt.Errorf("unexpected redis response: %s", line)
	}

	// Read bulk string length
	lengthStr := strings.TrimSpace(line[1:])
	length, err := strconv.Atoi(lengthStr)
	if err != nil {
		return nil, err
	}

	buf := make([]byte, length)
	if _, err := io.ReadFull(reader, buf); err != nil {
		return nil, err
	}
	// Discard trailing \r\n
	_, _ = reader.ReadString('\n')

	var sess Session
	if err := json.Unmarshal(buf, &sess); err != nil {
		return nil, fmt.Errorf("unmarshal session: %w", err)
	}
	return &sess, nil
}

// Delete removes a session (hashed key and any legacy plaintext key).
func (r *RedisSessionStore) Delete(ctx context.Context, sessionID string) error {
	conn, err := r.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	reader := bufio.NewReader(conn)
	for _, key := range []string{r.keyPrefix + HashSessionID(sessionID), r.keyPrefix + sessionID} {
		if err := writeRESPCommand(conn, "DEL", key); err != nil {
			return err
		}
		if _, err := reader.ReadString('\n'); err != nil {
			return err
		}
	}
	return nil
}

// DeleteUserSessions invalidates all active sessions for a user ID.
func (r *RedisSessionStore) DeleteUserSessions(ctx context.Context, userID string) error {
	conn, err := r.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	userSetKey := r.keyPrefix + "user:" + userID
	// SMEMBERS sess:user:<userID>
	if err := writeRESPCommand(conn, "SMEMBERS", userSetKey); err != nil {
		return err
	}

	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "*") {
		return err
	}

	countStr := strings.TrimSpace(line[1:])
	count, _ := strconv.Atoi(countStr)
	var sessionIDs []string
	for i := 0; i < count; i++ {
		bulkLine, _ := reader.ReadString('\n')
		l, _ := strconv.Atoi(strings.TrimSpace(bulkLine[1:]))
		b := make([]byte, l)
		_, _ = io.ReadFull(reader, b)
		_, _ = reader.ReadString('\n')
		sessionIDs = append(sessionIDs, string(b))
	}

	// Delete all session keys
	for _, sid := range sessionIDs {
		_ = writeRESPCommand(conn, "DEL", r.keyPrefix+sid)
		_, _ = reader.ReadString('\n')
	}
	_ = writeRESPCommand(conn, "DEL", userSetKey)
	_, _ = reader.ReadString('\n')

	return nil
}

// writeRESPCommand writes an array of bulk strings representing a Redis command.
func writeRESPCommand(w io.Writer, args ...string) error {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("*%d\r\n", len(args)))
	for _, arg := range args {
		sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(arg), arg))
	}
	_, err := w.Write([]byte(sb.String()))
	return err
}

var _ SessionStore = (*RedisSessionStore)(nil)
