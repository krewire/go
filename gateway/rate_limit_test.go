package gateway

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krewire/krewire/pkg/redis"
)

func TestMemoryRateLimitStore(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryRateLimitStoreWithOptions(1*time.Second, 2*time.Second)
	defer store.Close()

	// Rate: 2 req/s, Burst: 2
	rate := 2.0
	burst := 2.0
	key := "client-1"

	// Req 1: allowed, 1 token remaining
	allowed, remaining, retryAfter, err := store.Allow(ctx, key, rate, burst)
	if err != nil || !allowed || remaining != 1 || retryAfter != 0 {
		t.Fatalf("expected allowed with 1 token remaining, got: allowed=%v, remaining=%d, retryAfter=%d, err=%v", allowed, remaining, retryAfter, err)
	}

	// Req 2: allowed, 0 tokens remaining
	allowed, remaining, retryAfter, err = store.Allow(ctx, key, rate, burst)
	if err != nil || !allowed || remaining != 0 || retryAfter != 0 {
		t.Fatalf("expected allowed with 0 tokens remaining, got: allowed=%v, remaining=%d, retryAfter=%d, err=%v", allowed, remaining, retryAfter, err)
	}

	// Req 3: rejected, retryAfter > 0
	allowed, remaining, retryAfter, err = store.Allow(ctx, key, rate, burst)
	if err != nil || allowed || remaining != 0 || retryAfter <= 0 {
		t.Fatalf("expected rejected with retryAfter > 0, got: allowed=%v, remaining=%d, retryAfter=%d, err=%v", allowed, remaining, retryAfter, err)
	}
}

type mockFailingStore struct{}

func (m *mockFailingStore) Allow(ctx context.Context, key string, rate, burst float64) (bool, int, int, error) {
	return false, 0, 0, ErrStoreUnavailable
}

func (m *mockFailingStore) Close() error {
	return nil
}

func TestRateLimiter_FallbackGracefulOnStoreFailure(t *testing.T) {
	// RateLimiter with failing distributed store must gracefully fall back to local in-memory store
	rl := NewRateLimiterWithOptions(RateLimiterOptions{
		Rate:    2,
		Burst:   2,
		Store:   &mockFailingStore{},
		Timeout: 50 * time.Millisecond,
	})
	defer rl.Close()

	// Even though primary store returns ErrStoreUnavailable, requests within burst must succeed via fallback
	for i := 0; i < 2; i++ {
		allowed, remaining, _ := rl.Allow("192.0.2.1")
		if !allowed {
			t.Fatalf("request %d should have been allowed via in-memory fallback", i+1)
		}
		if remaining != 1-i {
			t.Errorf("request %d: expected remaining %d, got %d", i+1, 1-i, remaining)
		}
	}

	// Request 3 exceeds burst: in-memory fallback correctly throttles it
	allowed, _, retryAfter := rl.Allow("192.0.2.1")
	if allowed {
		t.Fatalf("request 3 should have been rejected by fallback limiter")
	}
	if retryAfter <= 0 {
		t.Errorf("expected positive retryAfter from fallback, got %d", retryAfter)
	}
}

func startMockRedisServer(t *testing.T, evalHandler func(key string, rate, burst, now float64) (allowed int, remaining int, retryAfter int)) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	stopCh := make(chan struct{})

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				select {
				case <-stopCh:
					return
				default:
					return
				}
			}

			go func(c net.Conn) {
				defer c.Close()
				reader := bufio.NewReader(c)

				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "*") {
						var count int
						_, _ = fmt.Sscanf(line, "*%d", &count)
						args := make([]string, count)
						for i := 0; i < count; i++ {
							lenLine, err := reader.ReadString('\n')
							if err != nil {
								return
							}
							lenLine = strings.TrimSpace(lenLine)
							var strLen int
							if strings.HasPrefix(lenLine, "$") {
								_, _ = fmt.Sscanf(lenLine, "$%d", &strLen)
								buf := make([]byte, strLen)
								if _, err := io.ReadFull(reader, buf); err != nil {
									return
								}
								// Read trailing \r\n
								_, _ = reader.ReadString('\n')
								args[i] = string(buf)
							} else {
								args[i] = lenLine
							}
						}

						if len(args) == 0 {
							continue
						}

						cmd := strings.ToUpper(args[0])
						switch cmd {
						case "PING":
							_, _ = c.Write([]byte("+PONG\r\n"))
						case "EVAL":
							// EVAL script numkeys key rate burst now cost
							if evalHandler != nil {
								if len(args) >= 7 {
									key := args[3]
									rate, _ := strconv.ParseFloat(args[4], 64)
									burst, _ := strconv.ParseFloat(args[5], 64)
									now, _ := strconv.ParseFloat(args[6], 64)
									allowed, rem, retry := evalHandler(key, rate, burst, now)
									resp := fmt.Sprintf("*3\r\n:%d\r\n:%d\r\n:%d\r\n", allowed, rem, retry)
									_, _ = c.Write([]byte(resp))
								}
							} else {
								_, _ = c.Write([]byte("-ERR eval failed\r\n"))
							}
						default:
							_, _ = c.Write([]byte("+OK\r\n"))
						}
					}
				}
			}(conn)
		}
	}()

	cleanup := func() {
		close(stopCh)
		_ = listener.Close()
	}

	return listener.Addr().String(), cleanup
}

func TestRedisRateLimitStore(t *testing.T) {
	var mu sync.Mutex
	tokens := 2.0
	lastTime := 0.0

	addr, cleanup := startMockRedisServer(t, func(key string, rate, burst, now float64) (int, int, int) {
		mu.Lock()
		defer mu.Unlock()

		if lastTime == 0.0 {
			tokens = burst
			lastTime = now
		} else {
			elapsed := now - lastTime
			tokens += elapsed * rate
			if tokens > burst {
				tokens = burst
			}
			lastTime = now
		}

		if tokens >= 1.0 {
			tokens -= 1.0
			return 1, int(tokens), 0
		}
		return 0, 0, 1
	})
	defer cleanup()

	redisClient, err := redis.NewClient(redis.Config{
		Address: addr,
		Timeout: 1 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	store, err := NewRedisRateLimitStore(RedisRateLimitStoreOptions{
		Client: redisClient,
		Prefix: "test_rl:",
	})
	if err != nil {
		t.Fatalf("NewRedisRateLimitStore: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	rate := 2.0
	burst := 2.0
	ip := "203.0.113.19"

	// Req 1: allowed
	allowed, rem, retry, err := store.Allow(ctx, ip, rate, burst)
	if err != nil || !allowed || rem != 1 || retry != 0 {
		t.Fatalf("req 1 failed: allowed=%v, rem=%d, retry=%d, err=%v", allowed, rem, retry, err)
	}

	// Req 2: allowed
	allowed, rem, retry, err = store.Allow(ctx, ip, rate, burst)
	if err != nil || !allowed || rem != 0 || retry != 0 {
		t.Fatalf("req 2 failed: allowed=%v, rem=%d, retry=%d, err=%v", allowed, rem, retry, err)
	}

	// Req 3: throttled
	allowed, rem, retry, err = store.Allow(ctx, ip, rate, burst)
	if err != nil || allowed || rem != 0 || retry != 1 {
		t.Fatalf("req 3 should be rejected: allowed=%v, rem=%d, retry=%d, err=%v", allowed, rem, retry, err)
	}
}

func TestRateLimiter_MiddlewareWithRedisStore(t *testing.T) {
	var mu sync.Mutex
	tokens := 1.0

	addr, cleanup := startMockRedisServer(t, func(key string, rate, burst, now float64) (int, int, int) {
		mu.Lock()
		defer mu.Unlock()
		if tokens >= 1.0 {
			tokens -= 1.0
			return 1, int(tokens), 0
		}
		return 0, 0, 2
	})
	defer cleanup()

	redisClient, _ := redis.NewClient(redis.Config{Address: addr})
	redisStore, _ := NewRedisRateLimitStore(RedisRateLimitStoreOptions{Client: redisClient})

	rl := NewRateLimiterWithOptions(RateLimiterOptions{
		Rate:  1,
		Burst: 1,
		Store: redisStore,
	})
	defer rl.Close()

	handler := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	}))

	// Request 1: 200 OK
	req1 := httptest.NewRequest("GET", "/ping", nil)
	w1 := httptest.NewRecorder()
	handler.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("req 1 expected 200, got %d", w1.Code)
	}

	// Request 2: 429 Too Many Requests
	req2 := httptest.NewRequest("GET", "/ping", nil)
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("req 2 expected 429, got %d", w2.Code)
	}
	if w2.Header().Get("Retry-After") != "2" {
		t.Errorf("expected Retry-After 2, got %q", w2.Header().Get("Retry-After"))
	}
}
