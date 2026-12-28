package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	// IdempotencyKeyHeader identifies a client-supplied idempotency key.
	IdempotencyKeyHeader = "Idempotency-Key"
	// IdempotencyReplayedHeader is set to "true" on cached replays.
	IdempotencyReplayedHeader = "X-Idempotency-Replayed"
)

var (
	// ErrIdempotencyConflict indicates a request with the same key is still in flight.
	ErrIdempotencyConflict = errors.New("idempotency: request in flight")
)

// IdempotencyRecord stores the outcome of an idempotent HTTP request.
type IdempotencyRecord struct {
	Fingerprint string
	StatusCode  int
	ContentType string
	Body        []byte
	InFlight    bool
	ExpiresAt   time.Time
}

// IdempotencyStore persists idempotency records across retries.
type IdempotencyStore interface {
	Begin(ctx context.Context, key, fingerprint string, ttl time.Duration) (existing *IdempotencyRecord, err error)
	Complete(ctx context.Context, key string, rec IdempotencyRecord) error
	Abort(ctx context.Context, key string) error
}

// MemoryIdempotencyStore is a concurrency-safe in-memory IdempotencyStore.
type MemoryIdempotencyStore struct {
	mu      sync.Mutex
	entries map[string]IdempotencyRecord
	now     func() time.Time
}

// NewMemoryIdempotencyStore creates a MemoryIdempotencyStore.
func NewMemoryIdempotencyStore() *MemoryIdempotencyStore {
	return &MemoryIdempotencyStore{
		entries: make(map[string]IdempotencyRecord),
		now:     time.Now,
	}
}

func (s *MemoryIdempotencyStore) Begin(_ context.Context, key, fingerprint string, ttl time.Duration) (*IdempotencyRecord, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.entries[key]; ok && now.Before(cur.ExpiresAt) {
		if cur.InFlight {
			return &cur, ErrIdempotencyConflict
		}
		cp := cur
		cp.Body = append([]byte(nil), cur.Body...)
		return &cp, nil
	}
	s.entries[key] = IdempotencyRecord{
		Fingerprint: fingerprint,
		InFlight:    true,
		ExpiresAt:   now.Add(ttl),
	}
	return nil, nil
}

func (s *MemoryIdempotencyStore) Complete(_ context.Context, key string, rec IdempotencyRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec.InFlight = false
	rec.Body = append([]byte(nil), rec.Body...)
	s.entries[key] = rec
	return nil
}

func (s *MemoryIdempotencyStore) Abort(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, key)
	return nil
}

// IdempotencyOptions configures the Idempotency middleware.
type IdempotencyOptions struct {
	Store       IdempotencyStore
	TTL         time.Duration
	MaxBodySize int64
}

type captureResponseWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (c *captureResponseWriter) WriteHeader(code int) {
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *captureResponseWriter) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	c.buf.Write(p)
	return c.ResponseWriter.Write(p)
}

// Idempotency deduplicates mutating HTTP requests (POST, PUT, PATCH) that
// carry an Idempotency-Key header.
func Idempotency(opts ...func(*IdempotencyOptions)) Middleware {
	cfg := IdempotencyOptions{
		Store:       NewMemoryIdempotencyStore(),
		TTL:         24 * time.Hour,
		MaxBodySize: 1 << 20, // 1 MiB
	}
	for _, fn := range opts {
		if fn != nil {
			fn(&cfg)
		}
	}
	if cfg.Store == nil {
		cfg.Store = NewMemoryIdempotencyStore()
	}
	if cfg.TTL <= 0 {
		cfg.TTL = 24 * time.Hour
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch {
				next.ServeHTTP(w, r)
				return
			}
			key := r.Header.Get(IdempotencyKeyHeader)
			if key == "" {
				next.ServeHTTP(w, r)
				return
			}

			var body []byte
			if r.Body != nil {
				limited := io.LimitReader(r.Body, cfg.MaxBodySize+1)
				var err error
				body, err = io.ReadAll(limited)
				if err != nil {
					http.Error(w, "failed to read request body", http.StatusBadRequest)
					return
				}
				if int64(len(body)) > cfg.MaxBodySize {
					http.Error(w, "request body too large for idempotency", http.StatusRequestEntityTooLarge)
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
			}

			sum := sha256.New()
			sum.Write([]byte(r.Method))
			sum.Write([]byte("\n"))
			sum.Write([]byte(r.URL.RequestURI()))
			sum.Write([]byte("\n"))
			sum.Write(body)
			fp := hex.EncodeToString(sum.Sum(nil))

			existing, err := cfg.Store.Begin(r.Context(), key, fp, cfg.TTL)
			if errors.Is(err, ErrIdempotencyConflict) {
				http.Error(w, "request with this idempotency key is already in progress", http.StatusConflict)
				return
			}
			if err != nil {
				http.Error(w, "idempotency store error", http.StatusInternalServerError)
				return
			}
			if existing != nil {
				if existing.Fingerprint != fp {
					http.Error(w, "idempotency key reused with a different request", http.StatusUnprocessableEntity)
					return
				}
				if existing.ContentType != "" {
					w.Header().Set("Content-Type", existing.ContentType)
				}
				w.Header().Set(IdempotencyReplayedHeader, "true")
				status := existing.StatusCode
				if status == 0 {
					status = http.StatusOK
				}
				w.WriteHeader(status)
				_, _ = w.Write(existing.Body)
				return
			}

			cw := &captureResponseWriter{ResponseWriter: w}
			next.ServeHTTP(cw, r)

			status := cw.status
			if status == 0 {
				status = http.StatusOK
			}
			if status >= 500 {
				_ = cfg.Store.Abort(r.Context(), key)
				return
			}
			_ = cfg.Store.Complete(r.Context(), key, IdempotencyRecord{
				Fingerprint: fp,
				StatusCode:  status,
				ContentType: cw.Header().Get("Content-Type"),
				Body:        cw.buf.Bytes(),
				ExpiresAt:   time.Now().Add(cfg.TTL),
			})
		})
	}
}
