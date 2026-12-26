package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/rbac"
)

func (s *Server) handleToolsList(p *mcpauth.Principal) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	visible := make([]map[string]any, 0, len(s.toolOrder))
	for _, name := range s.toolOrder {
		t := s.tools[name]
		defaultPerm := rbac.Permission{Resource: "tools", Action: name}
		if err := Authorize(s.evaluator, p, "", t.Policy, defaultPerm); err != nil {
			continue
		}
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		visible = append(visible, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"inputSchema": schema,
		})
	}
	return map[string]any{"tools": visible}
}

func (s *Server) handleToolsCall(ctx context.Context, p *mcpauth.Principal, params json.RawMessage) (any, *Error) {
	var call struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		TenantID  string          `json:"tenant_id,omitempty"`
	}
	if err := json.Unmarshal(params, &call); err != nil || call.Name == "" {
		return nil, &Error{Code: CodeInvalidParams, Message: "invalid tools/call params"}
	}

	s.mu.RLock()
	tool, ok := s.tools[call.Name]
	s.mu.RUnlock()
	if !ok {
		return nil, &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown tool: %s", call.Name)}
	}

	defaultPerm := rbac.Permission{Resource: "tools", Action: call.Name}
	if err := Authorize(s.evaluator, p, call.TenantID, tool.Policy, defaultPerm); err != nil {
		s.recordAudit(ctx, p, "mcp.tool.denied", "tools", call.Name, "denied", map[string]any{
			"reason": err.Error(),
		})
		return nil, mapAuthError(err)
	}

	if tool.Handler == nil {
		return nil, &Error{Code: CodeInternalError, Message: "tool has no handler"}
	}

	out, err := tool.Handler(ctx, call.Arguments)
	if err != nil {
		s.recordAudit(ctx, p, "mcp.tool.call", "tools", call.Name, "failure", map[string]any{
			"error": err.Error(),
		})
		return map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": err.Error()}},
		}, nil
	}

	s.recordAudit(ctx, p, "mcp.tool.call", "tools", call.Name, "success", nil)

	text := ""
	switch v := out.(type) {
	case string:
		text = v
	default:
		b, _ := json.Marshal(v)
		text = string(b)
	}
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
	}, nil
}

func (s *Server) handleResourcesList(p *mcpauth.Principal) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	visible := make([]map[string]any, 0, len(s.resOrder))
	for _, uri := range s.resOrder {
		r := s.resources[uri]
		defaultPerm := rbac.Permission{Resource: "resources", Action: "read"}
		if err := Authorize(s.evaluator, p, "", r.Policy, defaultPerm); err != nil {
			continue
		}
		visible = append(visible, map[string]any{
			"uri":         r.URI,
			"name":        r.Name,
			"description": r.Description,
			"mimeType":    r.MimeType,
		})
	}
	return map[string]any{"resources": visible}
}

func (s *Server) handleResourcesRead(ctx context.Context, p *mcpauth.Principal, params json.RawMessage) (any, *Error) {
	var req struct {
		URI      string `json:"uri"`
		TenantID string `json:"tenant_id,omitempty"`
	}
	if err := json.Unmarshal(params, &req); err != nil || req.URI == "" {
		return nil, &Error{Code: CodeInvalidParams, Message: "invalid resources/read params"}
	}

	s.mu.RLock()
	res, ok := s.resources[req.URI]
	s.mu.RUnlock()
	if !ok {
		return nil, &Error{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown resource: %s", req.URI)}
	}

	defaultPerm := rbac.Permission{Resource: "resources", Action: "read"}
	if err := Authorize(s.evaluator, p, req.TenantID, res.Policy, defaultPerm); err != nil {
		s.recordAudit(ctx, p, "mcp.resource.denied", "resources", req.URI, "denied", map[string]any{
			"reason": err.Error(),
		})
		return nil, mapAuthError(err)
	}

	if res.Handler == nil {
		return nil, &Error{Code: CodeInternalError, Message: "resource has no handler"}
	}

	content, mimeType, err := res.Handler(ctx, req.URI)
	if err != nil {
		s.recordAudit(ctx, p, "mcp.resource.read", "resources", req.URI, "failure", map[string]any{
			"error": err.Error(),
		})
		return nil, &Error{Code: CodeInternalError, Message: err.Error()}
	}
	if mimeType == "" {
		mimeType = res.MimeType
	}
	if mimeType == "" {
		mimeType = "text/plain"
	}

	s.recordAudit(ctx, p, "mcp.resource.read", "resources", req.URI, "success", nil)
	return map[string]any{
		"contents": []map[string]any{{
			"uri":      req.URI,
			"mimeType": mimeType,
			"text":     content,
		}},
	}, nil
}

func (s *Server) recordAudit(ctx context.Context, p *mcpauth.Principal, action, resource, targetID, status string, meta map[string]any) {
	if s.audit == nil {
		return
	}
	actorID := "anonymous"
	tenantID := ""
	if p != nil {
		actorID = p.UserID
		tenantID = p.TenantID
	}
	_ = s.audit.Record(ctx, &audit.Event{
		Timestamp: time.Now().UTC(),
		ActorID:   actorID,
		TenantID:  tenantID,
		Action:    action,
		Resource:  resource,
		TargetID:  targetID,
		Status:    status,
		Source:    "mcp",
		Metadata:  meta,
	})
}

func quotaKey(p *mcpauth.Principal) string {
	if p.TenantID != "" {
		return "tenant:" + p.TenantID
	}
	return "user:" + p.UserID
}

func mapAuthError(err error) *Error {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return &Error{Code: CodeUnauthenticated, Message: err.Error()}
	case errors.Is(err, ErrTierRequired), errors.Is(err, ErrFeatureRequired):
		return &Error{Code: CodeTierRequired, Message: err.Error()}
	case errors.Is(err, ErrForbidden):
		return &Error{Code: CodeForbidden, Message: err.Error()}
	case errors.Is(err, ErrRateLimited):
		return &Error{Code: CodeRateLimited, Message: err.Error()}
	default:
		return &Error{Code: CodeInternalError, Message: err.Error()}
	}
}

func errorResponse(id any, code int, msg string, data any) *Response {
	return &Response{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &Error{Code: code, Message: msg, Data: data},
	}
}
