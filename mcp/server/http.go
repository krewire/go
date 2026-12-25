package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
)

const defaultMaxBodyBytes int64 = 1 << 20 // 1 MiB

// HTTPOptions configures the HTTP + SSE transport for an MCP Server.
type HTTPOptions struct {
	AllowedOrigins []string
	MaxBodyBytes   int64
	OIDCSSO        *mcpauth.OIDCSSOHandler
	SAMLSSO        *mcpauth.SAMLSSOHandler
}

type sseSession struct {
	id       string
	tenantID string
	queue    chan *Response
	done     chan struct{}
	once     sync.Once
}

func (s *sseSession) close() {
	s.once.Do(func() { close(s.done) })
}

// HTTPHandler exposes a Server over HTTP POST, SSE, and optional SSO endpoints.
type HTTPHandler struct {
	srv      *Server
	opts     HTTPOptions
	mux      *http.ServeMux
	mu       sync.RWMutex
	sessions map[string]*sseSession
	byKey    map[string]int
}

// NewHTTPHandler constructs an HTTPHandler for srv.
func NewHTTPHandler(srv *Server, opts HTTPOptions) *HTTPHandler {
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = defaultMaxBodyBytes
	}
	h := &HTTPHandler{
		srv:      srv,
		opts:     opts,
		mux:      http.NewServeMux(),
		sessions: make(map[string]*sseSession),
		byKey:    make(map[string]int),
	}
	h.routes()
	return h
}

func (h *HTTPHandler) routes() {
	h.mux.HandleFunc("/mcp/health", h.handleHealth)
	h.mux.HandleFunc("/mcp", h.handleUnified)
	h.mux.HandleFunc("/mcp/sse", h.handleSSE)
	h.mux.HandleFunc("/mcp/message", h.handleMessage)

	if h.opts.OIDCSSO != nil {
		h.mux.HandleFunc("/mcp/sso/oidc/login", h.opts.OIDCSSO.HandleLogin)
		h.mux.HandleFunc("/mcp/sso/oidc/callback", h.opts.OIDCSSO.HandleCallback)
	}
	if h.opts.SAMLSSO != nil {
		h.mux.HandleFunc("/mcp/sso/saml/metadata", h.opts.SAMLSSO.HandleMetadata)
		h.mux.HandleFunc("/mcp/sso/saml/acs", h.opts.SAMLSSO.HandleACS)
	}
}

// ServeHTTP applies baseline security headers and CORS checks before routing.
func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

	if origin := r.Header.Get("Origin"); origin != "" {
		if !h.originAllowed(origin) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	h.mux.ServeHTTP(w, r)
}

func (h *HTTPHandler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":    "ok",
		"server":    h.srv.name,
		"version":   h.srv.version,
		"oidc_sso":  h.opts.OIDCSSO != nil,
		"saml_sso":  h.opts.SAMLSSO != nil,
		"timestamp": time.Now().UTC(),
	})
}

func (h *HTTPHandler) handleUnified(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.handleJSONRPC(w, r)
	case http.MethodGet:
		h.handleSSE(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *HTTPHandler) authenticateRequest(r *http.Request) (context.Context, *mcpauth.Principal, int, error) {
	cred := mcpauth.ExtractCredential(r)
	if h.srv.authenticator == nil {
		if h.srv.allowAnonymous && cred.BearerToken == "" && cred.APIKey == "" {
			return r.Context(), nil, http.StatusOK, nil
		}
		return nil, nil, http.StatusUnauthorized, errors.New("authenticator not configured")
	}

	p, err := h.srv.authenticator.Authenticate(r.Context(), cred)
	if err != nil {
		if h.srv.allowAnonymous && errors.Is(err, mcpauth.ErrUnauthenticated) {
			return r.Context(), nil, http.StatusOK, nil
		}
		h.srv.recordAudit(r.Context(), nil, "auth.failure", "mcp", r.URL.Path, "failure", map[string]any{
			"reason": err.Error(),
		})
		return nil, nil, http.StatusUnauthorized, err
	}

	ctx := mcpauth.WithPrincipal(r.Context(), p)
	return ctx, p, http.StatusOK, nil
}

func (h *HTTPHandler) handleJSONRPC(w http.ResponseWriter, r *http.Request) {
	ctx, _, code, err := h.authenticateRequest(r)
	if err != nil {
		writeAuthError(w, code, err.Error())
		return
	}

	req, parseErr := h.decodeRPC(w, r)
	if parseErr != nil {
		writeJSONRPC(w, http.StatusBadRequest, errorResponse(nil, CodeParseError, parseErr.Error(), nil))
		return
	}

	resp := h.srv.HandleRequest(ctx, req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	status := http.StatusOK
	if resp.Error != nil {
		switch resp.Error.Code {
		case CodeUnauthenticated:
			status = http.StatusUnauthorized
		case CodeTierRequired:
			status = http.StatusPaymentRequired
		case CodeForbidden:
			status = http.StatusForbidden
		case CodeRateLimited:
			status = http.StatusTooManyRequests
			if data, ok := resp.Error.Data.(map[string]any); ok {
				if sec, ok := data["retry_after_seconds"].(int); ok && sec > 0 {
					w.Header().Set("Retry-After", strconv.Itoa(sec))
				}
			}
		}
	}
	writeJSONRPC(w, status, resp)
}

func (h *HTTPHandler) handleSSE(w http.ResponseWriter, r *http.Request) {
	_, p, code, err := h.authenticateRequest(r)
	if err != nil {
		writeAuthError(w, code, err.Error())
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	key := "anonymous"
	tier := "free"
	if p != nil {
		key = quotaKey(p)
		tier = p.EffectiveTier()
	}

	quota := h.srv.limiter.QuotaFor(tier)
	sessID := newSessionID()
	sess := &sseSession{
		id:       sessID,
		tenantID: key,
		queue:    make(chan *Response, 32),
		done:     make(chan struct{}),
	}

	h.mu.Lock()
	if quota.MaxConcurrentSessions > 0 && h.byKey[key] >= quota.MaxConcurrentSessions {
		h.mu.Unlock()
		http.Error(w, "max concurrent sessions reached for tier", http.StatusTooManyRequests)
		return
	}
	h.sessions[sessID] = sess
	h.byKey[key]++
	h.mu.Unlock()

	defer func() {
		sess.close()
		h.mu.Lock()
		delete(h.sessions, sessID)
		if h.byKey[key] > 1 {
			h.byKey[key]--
		} else {
			delete(h.byKey, key)
		}
		h.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /mcp/message?sessionId=%s\n\n", sessID)
	flusher.Flush()

	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-sess.done:
			return
		case <-keepAlive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case resp := <-sess.queue:
			b, _ := json.Marshal(resp)
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}

func (h *HTTPHandler) handleMessage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, _, code, err := h.authenticateRequest(r)
	if err != nil {
		writeAuthError(w, code, err.Error())
		return
	}

	sessID := r.URL.Query().Get("sessionId")
	h.mu.RLock()
	sess, ok := h.sessions[sessID]
	h.mu.RUnlock()
	if !ok {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	req, parseErr := h.decodeRPC(w, r)
	if parseErr != nil {
		writeJSONRPC(w, http.StatusBadRequest, errorResponse(nil, CodeParseError, parseErr.Error(), nil))
		return
	}

	resp := h.srv.HandleRequest(ctx, req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	select {
	case sess.queue <- resp:
		w.WriteHeader(http.StatusAccepted)
	case <-sess.done:
		http.Error(w, "session closed", http.StatusGone)
	default:
		http.Error(w, "session queue saturated", http.StatusServiceUnavailable)
	}
}

func (h *HTTPHandler) decodeRPC(w http.ResponseWriter, r *http.Request) (Request, error) {
	body := http.MaxBytesReader(w, r.Body, h.opts.MaxBodyBytes)
	raw, err := io.ReadAll(body)
	if err != nil {
		return Request{}, err
	}
	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return Request{}, err
	}
	return req, nil
}

func (h *HTTPHandler) originAllowed(origin string) bool {
	if len(h.opts.AllowedOrigins) == 0 {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "http" || u.User != nil {
			return false
		}
		host := strings.ToLower(u.Hostname())
		return host == "localhost" || host == "127.0.0.1"
	}
	for _, allowed := range h.opts.AllowedOrigins {
		if allowed == "*" || strings.EqualFold(allowed, origin) {
			return true
		}
	}
	return false
}

func writeAuthError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":   "unauthorized",
		"message": msg,
	})
}

func writeJSONRPC(w http.ResponseWriter, status int, resp *Response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func newSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
