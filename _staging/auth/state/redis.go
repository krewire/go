package state

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RedisOptions configures a Redis-backed store.
type RedisOptions struct {
	Addr        string        // host:port, default "127.0.0.1:6379"
	Password    string        // optional AUTH password
	Username    string        // optional ACL user (Redis 6+), used with Password
	DB          int           // database index, default 0
	TLS         *tls.Config   // non-nil dials TLS (rediss://)
	DialTimeout time.Duration // default 2s; also bounds each command
	KeyPrefix   string        // default "krewire:state:"
	// MaxIdle bounds pooled idle connections (default 8).
	MaxIdle int
}

// ParseRedisURL reads redis://[[user]:password@]host[:port][/db] or
// rediss:// (TLS) into options.
func ParseRedisURL(raw string) (RedisOptions, error) {
	var opts RedisOptions
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return opts, fmt.Errorf("state: invalid redis URL: %w", err)
	}
	switch u.Scheme {
	case "redis":
	case "rediss":
		opts.TLS = &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
	default:
		return opts, fmt.Errorf("state: redis URL must use redis:// or rediss://, got %q", u.Scheme)
	}
	if u.Host == "" {
		return opts, errors.New("state: redis URL has no host")
	}
	opts.Addr = u.Host
	if u.Port() == "" {
		opts.Addr = net.JoinHostPort(u.Hostname(), "6379")
	}
	if u.User != nil {
		opts.Username = u.User.Username()
		opts.Password, _ = u.User.Password()
		if opts.Password == "" {
			// redis://secret@host is commonly used for a bare password.
			opts.Password, opts.Username = opts.Username, ""
		}
	}
	if db := strings.Trim(u.Path, "/"); db != "" {
		n, err := strconv.Atoi(db)
		if err != nil || n < 0 {
			return opts, fmt.Errorf("state: invalid redis database %q", db)
		}
		opts.DB = n
	}
	return opts, nil
}

// Redis is a Store on a Redis server (2.6 or newer; Lua scripting is used
// for the multi-step operations). Keys expire through Redis TTLs.
type Redis struct {
	opts RedisOptions
	idle chan *redisConn
}

// NewRedis returns a Redis-backed store. Connections are opened lazily.
func NewRedis(opts RedisOptions) *Redis {
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:6379"
	}
	if opts.DialTimeout <= 0 {
		opts.DialTimeout = 2 * time.Second
	}
	if opts.KeyPrefix == "" {
		opts.KeyPrefix = "krewire:state:"
	}
	if opts.MaxIdle <= 0 {
		opts.MaxIdle = 8
	}
	return &Redis{opts: opts, idle: make(chan *redisConn, opts.MaxIdle)}
}

// Close releases pooled connections.
func (r *Redis) Close() error {
	for {
		select {
		case c := <-r.idle:
			_ = c.conn.Close()
		default:
			return nil
		}
	}
}

// Ping checks connectivity.
func (r *Redis) Ping(ctx context.Context) error {
	_, err := r.do(ctx, "PING")
	return err
}

type redisConn struct {
	conn net.Conn
	rd   *bufio.Reader
}

func (r *Redis) dial(ctx context.Context) (*redisConn, error) {
	d := &net.Dialer{Timeout: r.opts.DialTimeout}
	var (
		conn net.Conn
		err  error
	)
	if r.opts.TLS != nil {
		td := &tls.Dialer{NetDialer: d, Config: r.opts.TLS}
		conn, err = td.DialContext(ctx, "tcp", r.opts.Addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", r.opts.Addr)
	}
	if err != nil {
		return nil, fmt.Errorf("state: redis dial %s: %w", r.opts.Addr, err)
	}
	c := &redisConn{conn: conn, rd: bufio.NewReader(conn)}
	if r.opts.Password != "" {
		args := []string{"AUTH", r.opts.Password}
		if r.opts.Username != "" {
			args = []string{"AUTH", r.opts.Username, r.opts.Password}
		}
		if _, err := c.roundTrip(ctx, r.opts.DialTimeout, args...); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("state: redis auth: %w", err)
		}
	}
	if r.opts.DB > 0 {
		if _, err := c.roundTrip(ctx, r.opts.DialTimeout, "SELECT", strconv.Itoa(r.opts.DB)); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("state: redis select: %w", err)
		}
	}
	return c, nil
}

// do runs one command on a pooled connection. Connections that saw an I/O
// or protocol error are discarded; server error replies keep them.
func (r *Redis) do(ctx context.Context, args ...string) (any, error) {
	var c *redisConn
	select {
	case c = <-r.idle:
	default:
		var err error
		if c, err = r.dial(ctx); err != nil {
			return nil, err
		}
	}
	reply, err := c.roundTrip(ctx, r.opts.DialTimeout, args...)
	var serverErr redisError
	if err != nil && !errors.As(err, &serverErr) {
		_ = c.conn.Close()
		return nil, err
	}
	select {
	case r.idle <- c:
	default:
		_ = c.conn.Close()
	}
	return reply, err
}

type redisError string

func (e redisError) Error() string { return "state: redis: " + string(e) }

func (c *redisConn) roundTrip(ctx context.Context, timeout time.Duration, args ...string) (any, error) {
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.conn.SetDeadline(deadline)
	var sb strings.Builder
	sb.WriteString("*" + strconv.Itoa(len(args)) + "\r\n")
	for _, a := range args {
		sb.WriteString("$" + strconv.Itoa(len(a)) + "\r\n" + a + "\r\n")
	}
	if _, err := io.WriteString(c.conn, sb.String()); err != nil {
		return nil, err
	}
	return readRESP(c.rd)
}

// readRESP parses one RESP2 reply: simple strings and integers, bulk
// strings (nil as nil), arrays, and errors as redisError.
func readRESP(rd *bufio.Reader) (any, error) {
	line, err := rd.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || !strings.HasSuffix(line, "\r\n") {
		return nil, fmt.Errorf("state: malformed redis reply %q", line)
	}
	body := line[1 : len(line)-2]
	switch line[0] {
	case '+':
		return body, nil
	case '-':
		return nil, redisError(body)
	case ':':
		return strconv.ParseInt(body, 10, 64)
	case '$':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(rd, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, n)
		for i := range out {
			if out[i], err = readRESP(rd); err != nil {
				var serverErr redisError
				if !errors.As(err, &serverErr) {
					return nil, err
				}
				out[i] = err
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("state: unexpected redis reply %q", line)
}

// ms renders a duration as whole milliseconds, rounded up.
func ms(d time.Duration) string {
	d = clampTTL(d)
	return strconv.FormatInt(int64((d+time.Millisecond-1)/time.Millisecond), 10)
}

// Lua scripts run atomically on the server.
const (
	redisIncrScript = `local n = redis.call('INCR', KEYS[1])
local t = redis.call('PTTL', KEYS[1])
if t < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
  t = tonumber(ARGV[1])
end
return {n, t}`
	redisCountScript = `local v = redis.call('GET', KEYS[1])
if not v then return {0, 0} end
return {tonumber(v) or 0, redis.call('PTTL', KEYS[1])}`
	redisTakeScript = `local v = redis.call('GET', KEYS[1])
if v then redis.call('DEL', KEYS[1]) end
return v`
)

func pairReply(reply any) (int64, time.Duration, error) {
	arr, ok := reply.([]any)
	if !ok || len(arr) != 2 {
		return 0, 0, fmt.Errorf("state: unexpected redis reply %v", reply)
	}
	n, ok1 := arr[0].(int64)
	t, ok2 := arr[1].(int64)
	if !ok1 || !ok2 {
		return 0, 0, fmt.Errorf("state: unexpected redis reply %v", reply)
	}
	if t < 0 {
		t = 0
	}
	return n, time.Duration(t) * time.Millisecond, nil
}

// Incr implements Counter.
func (r *Redis) Incr(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	reply, err := r.do(ctx, "EVAL", redisIncrScript, "1", r.opts.KeyPrefix+key, ms(window))
	if err != nil {
		return 0, 0, err
	}
	return pairReply(reply)
}

// Count implements Counter.
func (r *Redis) Count(ctx context.Context, key string) (int64, time.Duration, error) {
	reply, err := r.do(ctx, "EVAL", redisCountScript, "1", r.opts.KeyPrefix+key)
	if err != nil {
		return 0, 0, err
	}
	return pairReply(reply)
}

// ClaimOnce implements Claimer with SET NX PX.
func (r *Redis) ClaimOnce(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	reply, err := r.do(ctx, "SET", r.opts.KeyPrefix+key, "1", "NX", "PX", ms(ttl))
	if err != nil {
		return false, err
	}
	return reply == "OK", nil
}

// Put implements KV.
func (r *Redis) Put(ctx context.Context, key, value string, ttl time.Duration) error {
	_, err := r.do(ctx, "SET", r.opts.KeyPrefix+key, value, "PX", ms(ttl))
	return err
}

// Get implements KV.
func (r *Redis) Get(ctx context.Context, key string) (string, error) {
	reply, err := r.do(ctx, "GET", r.opts.KeyPrefix+key)
	return stringReply(reply, err)
}

// Take implements KV with an atomic GET+DEL script.
func (r *Redis) Take(ctx context.Context, key string) (string, error) {
	reply, err := r.do(ctx, "EVAL", redisTakeScript, "1", r.opts.KeyPrefix+key)
	return stringReply(reply, err)
}

func stringReply(reply any, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if reply == nil {
		return "", ErrNotFound
	}
	s, ok := reply.(string)
	if !ok {
		return "", fmt.Errorf("state: unexpected redis reply %v", reply)
	}
	return s, nil
}

// Delete implements Counter and KV.
func (r *Redis) Delete(ctx context.Context, key string) error {
	_, err := r.do(ctx, "DEL", r.opts.KeyPrefix+key)
	return err
}

var _ Store = (*Redis)(nil)
