package web

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type requestIDCtxKey struct{}

// RequestID reads an incoming X-Request-ID header or generates a 16-byte CSPRNG
// hex identifier, stores it in the request context, and echoes it on the response.
func RequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
			if id == "" {
				var buf [16]byte
				_, _ = rand.Read(buf[:])
				id = hex.EncodeToString(buf[:])
			}
			w.Header().Set("X-Request-ID", id)
			ctx := context.WithValue(r.Context(), requestIDCtxKey{}, id)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequestIDFrom returns the request ID stored by RequestID middleware.
func RequestIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(requestIDCtxKey{}).(string)
	return v
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

// RateLimit returns a per-client-IP token-bucket rate limiter middleware.
// When a client exceeds the burst/refill budget, it responds with 429 Too Many
// Requests and a Retry-After header.
func RateLimit(rps float64, burst int) Middleware {
	if rps <= 0 {
		rps = 10
	}
	if burst <= 0 {
		burst = 1
	}
	var (
		mu      sync.Mutex
		buckets = make(map[string]*tokenBucket)
	)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r)
			now := time.Now()
			mu.Lock()
			b, ok := buckets[ip]
			if !ok {
				b = &tokenBucket{tokens: float64(burst), last: now}
				buckets[ip] = b
			} else {
				elapsed := now.Sub(b.last).Seconds()
				b.tokens += elapsed * rps
				if b.tokens > float64(burst) {
					b.tokens = float64(burst)
				}
				b.last = now
			}
			if b.tokens < 1 {
				retry := int((1 - b.tokens) / rps)
				if retry < 1 {
					retry = 1
				}
				mu.Unlock()
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "rate limit exceeded"})
				return
			}
			b.tokens -= 1
			mu.Unlock()
			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			return strings.TrimSpace(first)
		}
		return xff
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gw          *gzip.Writer
	wroteHeader bool
	skip        bool
}

func (g *gzipResponseWriter) shouldSkip(status int) bool {
	if status == http.StatusNoContent || status == http.StatusNotModified || status < 200 {
		return true
	}
	ct := strings.ToLower(g.Header().Get("Content-Type"))
	return strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "application/zip") ||
		strings.HasPrefix(ct, "application/gzip")
}

func (g *gzipResponseWriter) WriteHeader(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if g.shouldSkip(status) {
		g.skip = true
		g.ResponseWriter.WriteHeader(status)
		return
	}
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.Header().Del("Content-Length")
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.skip {
		return g.ResponseWriter.Write(p)
	}
	return g.gw.Write(p)
}

// Compress returns middleware that gzips compressible HTTP responses when the
// client sends Accept-Encoding: gzip.
func Compress() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead || !strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip") {
				next.ServeHTTP(w, r)
				return
			}
			gw := gzip.NewWriter(w)
			grw := &gzipResponseWriter{ResponseWriter: w, gw: gw}
			defer func() {
				if !grw.skip {
					_ = gw.Close()
				}
			}()
			next.ServeHTTP(grw, r)
		})
	}
}
