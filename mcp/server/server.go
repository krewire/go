package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/rbac"
)

// ProtocolVersion is the supported MCP specification version.
const ProtocolVersion = "2024-11-05"

// Standard JSON-RPC 2.0 and MCP security error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603

	CodeUnauthenticated = -32001
	CodeTierRequired    = -32002
	CodeForbidden       = -32003
	CodeRateLimited     = -32029
)

// Request represents a JSON-RPC 2.0 request or notification.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response represents a JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}

// Error represents a JSON-RPC 2.0 error payload.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// ToolHandler executes an MCP tool invocation.
type ToolHandler func(ctx context.Context, args json.RawMessage) (any, error)

// Tool describes an MCP tool with its JSON schema and security policy.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
	Policy      Policy         `json:"-"`
	Handler     ToolHandler    `json:"-"`
}

// ResourceHandler reads an MCP resource by URI.
type ResourceHandler func(ctx context.Context, uri string) (string, string, error)

// Resource describes an MCP resource and its security policy.
type Resource struct {
	URI         string          `json:"uri"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	MimeType    string          `json:"mimeType,omitempty"`
	Policy      Policy          `json:"-"`
	Handler     ResourceHandler `json:"-"`
}

// Option configures a Server instance.
type Option func(*Server)

// WithServerInfo sets the server name and version advertised in initialize.
func WithServerInfo(name, version string) Option {
	return func(s *Server) {
		if name != "" {
			s.name = name
		}
		if version != "" {
			s.version = version
		}
	}
}

// WithAuthenticator sets the Authenticator used by HTTP and RPC layers.
func WithAuthenticator(a mcpauth.Authenticator) Option {
	return func(s *Server) { s.authenticator = a }
}

// WithRBAC sets the RBAC policy evaluator.
func WithRBAC(e *rbac.Evaluator) Option {
	return func(s *Server) {
		if e != nil {
			s.evaluator = e
		}
	}
}

// WithTierQuotas configures per-tier rate limits and session limits.
func WithTierQuotas(quotas map[string]TierQuota) Option {
	return func(s *Server) {
		s.limiter = NewTierLimiter(quotas, time.Minute)
	}
}

// WithAuditLedger sets the tamper-evident audit ledger for MCP events.
func WithAuditLedger(l audit.Ledger) Option {
	return func(s *Server) { s.audit = l }
}

// WithAllowAnonymous permits unauthenticated calls to tools/resources that
// explicitly set Policy.AllowAnonymous = true. Default is false (fail-closed).
func WithAllowAnonymous(allow bool) Option {
	return func(s *Server) { s.allowAnonymous = allow }
}

// Server is a security-governed MCP JSON-RPC server.
type Server struct {
	name           string
	version        string
	authenticator  mcpauth.Authenticator
	evaluator      *rbac.Evaluator
	limiter        *TierLimiter
	audit          audit.Ledger
	allowAnonymous bool

	mu        sync.RWMutex
	tools     map[string]Tool
	toolOrder []string
	resources map[string]Resource
	resOrder  []string
}

// New creates a new MCP Server with RBAC, tiering, and audit support.
func New(opts ...Option) *Server {
	s := &Server{
		name:      "krewire-mcp",
		version:   "0.1.0",
		evaluator: rbac.NewEvaluator(),
		limiter:   NewTierLimiter(DefaultTierQuotas(), time.Minute),
		tools:     make(map[string]Tool),
		resources: make(map[string]Resource),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// RegisterTool adds or replaces a tool on the server.
func (s *Server) RegisterTool(t Tool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.tools[t.Name]; !exists {
		s.toolOrder = append(s.toolOrder, t.Name)
	}
	s.tools[t.Name] = t
}

// RegisterResource adds or replaces a resource on the server.
func (s *Server) RegisterResource(r Resource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.resources[r.URI]; !exists {
		s.resOrder = append(s.resOrder, r.URI)
	}
	s.resources[r.URI] = r
}

// Authenticator returns the configured Authenticator.
func (s *Server) Authenticator() mcpauth.Authenticator { return s.authenticator }

// Limiter returns the configured TierLimiter.
func (s *Server) Limiter() *TierLimiter { return s.limiter }

// HandleRequest processes a single JSON-RPC 2.0 request.
func (s *Server) HandleRequest(ctx context.Context, req Request) *Response {
	if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}

	principal := mcpauth.PrincipalFromContext(ctx)
	if principal == nil && !s.allowAnonymous && req.Method != "initialize" && req.Method != "ping" {
		return errorResponse(req.ID, CodeUnauthenticated, "authentication required", nil)
	}

	if principal != nil && s.limiter != nil && req.Method != "initialize" && req.Method != "ping" {
		key := quotaKey(principal)
		if ok, retryAfter, _ := s.limiter.Allow(key, principal.EffectiveTier()); !ok {
			s.recordAudit(ctx, principal, "mcp.quota.exceeded", "mcp", req.Method, "denied", map[string]any{
				"tier":        principal.EffectiveTier(),
				"retry_after": retryAfter.Seconds(),
			})
			return errorResponse(req.ID, CodeRateLimited, ErrRateLimited.Error(), map[string]any{
				"retry_after_seconds": int(retryAfter.Seconds()),
				"tier":                principal.EffectiveTier(),
			})
		}
	}

	res, rpcErr := s.dispatch(ctx, principal, req.Method, req.Params)
	if rpcErr != nil {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: res}
}

func (s *Server) dispatch(ctx context.Context, p *mcpauth.Principal, method string, params json.RawMessage) (any, *Error) {
	switch method {
	case "initialize":
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    s.name,
				"version": s.version,
			},
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "tools/list":
		return s.handleToolsList(p), nil

	case "tools/call":
		return s.handleToolsCall(ctx, p, params)

	case "resources/list":
		return s.handleResourcesList(p), nil

	case "resources/read":
		return s.handleResourcesRead(ctx, p, params)

	default:
		return nil, &Error{Code: CodeMethodNotFound, Message: fmt.Sprintf("method not found: %s", method)}
	}
}
