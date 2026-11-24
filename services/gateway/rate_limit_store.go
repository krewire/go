package gateway

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/krewire/krewire/pkg/redis"
)

var (
	// ErrStoreUnavailable is returned when a rate limit store fails or is unreachable.
	ErrStoreUnavailable = errors.New("rate limit store unavailable")
)

const (
	// DefaultRate is the default allowed requests per second.
	DefaultRate = 100.0

	// DefaultBurst is the default maximum burst capacity.
	DefaultBurst = 200.0

	// DefaultPruneInterval is how often inactive client buckets are pruned from memory.
	DefaultPruneInterval = 5 * time.Minute

	// DefaultMaxIdleDuration is how long a bucket can remain idle before being purged.
	DefaultMaxIdleDuration = 10 * time.Minute

	// DefaultRedisPrefix is the default Redis key prefix for rate limits.
	DefaultRedisPrefix = "rl:"

	// DefaultRedisTimeout is the default network timeout for Redis operations.
	DefaultRedisTimeout = 2 * time.Second

	// DefaultEvaluationTimeout bounds individual rate limit evaluation operations.
	DefaultEvaluationTimeout = 500 * time.Millisecond
)

// RateLimitStore abstracts atomic token-bucket or sliding-window rate limit state storage.
type RateLimitStore interface {
	// Allow evaluates whether a request for key should be permitted given rate (tokens/sec) and burst capacity.
	// Returns allowed (bool), remaining tokens (int), retryAfter (seconds), and error if store operation failed.
	Allow(ctx context.Context, key string, rate, burst float64) (allowed bool, remaining int, retryAfter int, err error)

	// Close cleans up connections or background resources.
	Close() error
}

// clientBucket tracks token-bucket rate limit state for a single client IP.
type clientBucket struct {
	tokens     float64
	lastRefill time.Time
}

// MemoryRateLimitStore implements an in-memory token-bucket rate limiter store.
type MemoryRateLimitStore struct {
	mu         sync.Mutex
	buckets    map[string]*clientBucket
	lastPruned time.Time
	pruneEvery time.Duration
	maxIdle    time.Duration
}

// NewMemoryRateLimitStore initializes a local in-memory rate limiter store with default intervals.
func NewMemoryRateLimitStore() *MemoryRateLimitStore {
	return NewMemoryRateLimitStoreWithOptions(DefaultPruneInterval, DefaultMaxIdleDuration)
}

// NewMemoryRateLimitStoreWithOptions initializes an in-memory rate limiter store with custom prune parameters.
func NewMemoryRateLimitStoreWithOptions(pruneEvery, maxIdle time.Duration) *MemoryRateLimitStore {
	if pruneEvery <= 0 {
		pruneEvery = DefaultPruneInterval
	}
	if maxIdle <= 0 {
		maxIdle = DefaultMaxIdleDuration
	}
	return &MemoryRateLimitStore{
		buckets:    make(map[string]*clientBucket),
		lastPruned: time.Now(),
		pruneEvery: pruneEvery,
		maxIdle:    maxIdle,
	}
}

// Allow atomically updates client token bucket and checks allowance.
func (s *MemoryRateLimitStore) Allow(ctx context.Context, key string, rate, burst float64) (bool, int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()

	// Prune inactive buckets to prevent unbounded memory growth
	if now.Sub(s.lastPruned) > s.pruneEvery {
		for k, b := range s.buckets {
			if now.Sub(b.lastRefill) > s.maxIdle {
				delete(s.buckets, k)
			}
		}
		s.lastPruned = now
	}

	b, ok := s.buckets[key]
	if !ok {
		b = &clientBucket{
			tokens:     burst,
			lastRefill: now,
		}
		s.buckets[key] = b
	}

	// Refill tokens based on elapsed duration
	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens += elapsed * rate
	if b.tokens > burst {
		b.tokens = burst
	}
	b.lastRefill = now

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, int(b.tokens), 0, nil
	}

	// Rate limit exceeded: calculate retry-after seconds
	missing := 1.0 - b.tokens
	retryAfter := int(math.Ceil(missing / rate))
	if retryAfter < 1 {
		retryAfter = 1
	}
	return false, 0, retryAfter, nil
}

// Close cleans up in-memory buckets.
func (s *MemoryRateLimitStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buckets = make(map[string]*clientBucket)
	return nil
}

// RedisRateLimitStoreOptions configures Redis-backed distributed rate limiting.
type RedisRateLimitStoreOptions struct {
	Client   *redis.Client
	Address  string
	Password string
	DB       int
	Timeout  time.Duration
	Prefix   string
}

// RedisRateLimitStore implements atomic distributed token-bucket rate limiting via Redis EVAL.
type RedisRateLimitStore struct {
	client *redis.Client
	prefix string
	owned  bool
}

// NewRedisRateLimitStore initializes a Redis-backed rate limiter store.
func NewRedisRateLimitStore(opts RedisRateLimitStoreOptions) (*RedisRateLimitStore, error) {
	prefix := opts.Prefix
	if prefix == "" {
		prefix = DefaultRedisPrefix
	}

	client := opts.Client
	owned := false
	if client == nil {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = DefaultRedisTimeout
		}
		addr := opts.Address
		if addr == "" {
			addr = "127.0.0.1:6379"
		}
		c, err := redis.NewClient(redis.Config{
			Address:  addr,
			Password: opts.Password,
			DB:       opts.DB,
			Timeout:  timeout,
		})
		if err != nil {
			return nil, fmt.Errorf("init redis client: %w", err)
		}
		client = c
		owned = true
	}

	return &RedisRateLimitStore{
		client: client,
		prefix: prefix,
		owned:  owned,
	}, nil
}

// redisTokenBucketScript executes atomic token bucket replenishment and deduction.
const redisTokenBucketScript = `
local key = KEYS[1]
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local cost = tonumber(ARGV[4]) or 1

local data = redis.call('HMGET', key, 'tokens', 'last')
local tokens = tonumber(data[1])
local last = tonumber(data[2])

if not tokens or not last then
    tokens = burst
    last = now
else
    local elapsed = math.max(0, now - last)
    tokens = math.min(burst, tokens + elapsed * rate)
    last = now
end

local allowed = 0
local remaining = 0
local retry_after = 0

if tokens >= cost then
    tokens = tokens - cost
    allowed = 1
    remaining = math.floor(tokens)
else
    local missing = cost - tokens
    retry_after = math.ceil(missing / rate)
    if retry_after < 1 then
        retry_after = 1
    end
    remaining = 0
end

redis.call('HMSET', key, 'tokens', tostring(tokens), 'last', tostring(last))
local ttl = math.max(1, math.ceil(burst / rate) * 2)
redis.call('EXPIRE', key, ttl)

return {allowed, remaining, retry_after}
`

// Allow executes atomic token evaluation in Redis via EVAL.
func (r *RedisRateLimitStore) Allow(ctx context.Context, key string, rate, burst float64) (bool, int, int, error) {
	if r == nil || r.client == nil {
		return false, 0, 0, ErrStoreUnavailable
	}

	fullKey := r.prefix + key
	nowSec := float64(time.Now().UnixNano()) / 1e9

	rateStr := strconv.FormatFloat(rate, 'f', 6, 64)
	burstStr := strconv.FormatFloat(burst, 'f', 6, 64)
	nowStr := strconv.FormatFloat(nowSec, 'f', 6, 64)

	res, err := r.client.Do(ctx, "EVAL", redisTokenBucketScript, "1", fullKey, rateStr, burstStr, nowStr, "1")
	if err != nil {
		return false, 0, 0, fmt.Errorf("redis eval rate limit: %w", err)
	}

	arr, ok := res.([]interface{})
	if !ok || len(arr) < 3 {
		return false, 0, 0, fmt.Errorf("unexpected redis eval response format: %v", res)
	}

	allowedVal := toInt64(arr[0]) == 1
	remaining := int(toInt64(arr[1]))
	retryAfter := int(toInt64(arr[2]))

	return allowedVal, remaining, retryAfter, nil
}

// Close closes the Redis client if it was created by NewRedisRateLimitStore.
func (r *RedisRateLimitStore) Close() error {
	if r.owned && r.client != nil {
		return r.client.Close()
	}
	return nil
}

func toInt64(v interface{}) int64 {
	switch val := v.(type) {
	case int64:
		return val
	case int:
		return int64(val)
	case float64:
		return int64(val)
	case string:
		i, _ := strconv.ParseInt(val, 10, 64)
		return i
	case []byte:
		i, _ := strconv.ParseInt(string(val), 10, 64)
		return i
	default:
		return 0
	}
}
