package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

// SupportedVersions are the protocol versions this client implements, newest
// first. The newest is offered; any of them is accepted from the server.
var SupportedVersions = []string{"2025-06-18", "2025-03-26"}

// Tool is a validated remote tool definition.
type Tool struct {
	Name         string          `json:"name"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	Annotations  *Annotations    `json:"annotations,omitempty"`
}

// Annotations are untrusted server hints. They may only make a call more
// restricted (destructive or non-read-only tools need approval); they never
// authorize anything.
type Annotations struct {
	ReadOnlyHint    *bool `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool `json:"destructiveHint,omitempty"`
	OpenWorldHint   *bool `json:"openWorldHint,omitempty"`
}

// Content is one item of a tool result.
type Content struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	MimeType string          `json:"mimeType,omitempty"`
	Data     string          `json:"data,omitempty"`
	Resource json.RawMessage `json:"resource,omitempty"`
}

// Result is a tools/call result. IsError reports a tool-level failure the
// model should see; it is not a Go error.
type Result struct {
	Content           []Content       `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
}

// session is one connected server.
type session struct {
	cfg  ServerConfig
	tr   transport
	next atomic.Int64

	mu      sync.Mutex
	pending map[string]chan reply
	stale   atomic.Bool // tools/list_changed received
	version string
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func (s *session) deliver(raw []byte) {
	var m message
	if err := json.Unmarshal(raw, &m); err != nil || m.JSONRPC != "2.0" {
		s.failPending(&Error{Code: CodeProtocol, Server: s.cfg.Name, Msg: "malformed JSON-RPC message from server"})
		return
	}
	if m.Method != "" && len(m.ID) == 0 {
		if m.Method == "notifications/tools/list_changed" {
			s.stale.Store(true)
		}
		return
	}
	if m.Method != "" {
		// Server-to-client requests (sampling, elicitation, roots) are not
		// supported; answer "method not found" so the server does not hang.
		resp, _ := json.Marshal(message{JSONRPC: "2.0", ID: m.ID, Error: &rpcError{Code: -32601, Message: "not supported by client"}})
		go s.tr.send(context.Background(), resp)
		return
	}
	s.mu.Lock()
	ch := s.pending[string(m.ID)]
	delete(s.pending, string(m.ID))
	s.mu.Unlock()
	if ch != nil {
		ch <- reply{msg: m}
	}
}

type reply struct {
	msg message
	err error
}

// failPending completes every in-flight request with err.
func (s *session) failPending(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ch := range s.pending {
		ch <- reply{err: err}
		delete(s.pending, id)
	}
}

// call sends a request and waits for its response.
func (s *session) call(ctx context.Context, method string, params any, out any) error {
	id := strconv.FormatInt(s.next.Add(1), 10)
	p, err := json.Marshal(params)
	if err != nil {
		return &Error{Code: CodeProtocol, Server: s.cfg.Name, Err: err}
	}
	req, _ := json.Marshal(message{JSONRPC: "2.0", ID: json.RawMessage(id), Method: method, Params: p})
	ch := make(chan reply, 1)
	s.mu.Lock()
	s.pending[id] = ch
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.pending, id); s.mu.Unlock() }()
	if err := s.tr.send(ctx, req); err != nil {
		return s.wrap(ctx, err)
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		m := r.msg
		if m.Error != nil {
			return &Error{Code: CodeServer, Server: s.cfg.Name, RPC: m.Error.Code, Msg: m.Error.Message}
		}
		if out != nil {
			if err := json.Unmarshal(m.Result, out); err != nil {
				return &Error{Code: CodeProtocol, Server: s.cfg.Name, Msg: method + " result", Err: err}
			}
		}
		return nil
	case <-ctx.Done():
		s.cancel(id, ctx.Err())
		return s.wrap(ctx, ctx.Err())
	case <-s.tr.done():
		return s.wrap(ctx, s.tr.err())
	}
}

// cancel tells the server to stop work on an abandoned request.
func (s *session) cancel(id string, reason error) {
	p, _ := json.Marshal(map[string]any{"requestId": json.RawMessage(id), "reason": reason.Error()})
	n, _ := json.Marshal(message{JSONRPC: "2.0", Method: "notifications/cancelled", Params: p})
	go s.tr.send(context.Background(), n)
}

func (s *session) notify(ctx context.Context, method string) error {
	n, _ := json.Marshal(message{JSONRPC: "2.0", Method: method})
	if err := s.tr.send(ctx, n); err != nil {
		return s.wrap(ctx, err)
	}
	return nil
}

func (s *session) wrap(ctx context.Context, err error) error {
	var e *Error
	switch {
	case errors.As(err, &e):
		return e
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		return &Error{Code: CodeTimeout, Server: s.cfg.Name, Err: err}
	case errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled):
		return &Error{Code: CodeCanceled, Server: s.cfg.Name, Err: err}
	case errors.Is(err, errTooLarge):
		return &Error{Code: CodeLimit, Server: s.cfg.Name, Err: err}
	}
	return &Error{Code: CodeTransport, Server: s.cfg.Name, Err: err}
}

// initialize performs version negotiation and capability discovery.
func (s *session) initialize(ctx context.Context) error {
	var res struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Tools *struct {
				ListChanged bool `json:"listChanged"`
			} `json:"tools"`
		} `json:"capabilities"`
	}
	params := map[string]any{
		"protocolVersion": SupportedVersions[0],
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "krewire-mcpclient", "version": "1"},
	}
	if err := s.call(ctx, "initialize", params, &res); err != nil {
		return err
	}
	if !slices.Contains(SupportedVersions, res.ProtocolVersion) {
		return errf(CodeUnsupportedVersion, s.cfg.Name, "server chose %q; supported %v", res.ProtocolVersion, SupportedVersions)
	}
	if res.Capabilities.Tools == nil {
		return errf(CodeCapability, s.cfg.Name, "server does not offer the tools capability")
	}
	s.version = res.ProtocolVersion
	s.tr.setProtocolVersion(res.ProtocolVersion)
	return s.notify(ctx, "notifications/initialized")
}

// listTools pages through tools/list. Invalid definitions are returned in
// rejected and never exposed.
func (s *session) listTools(ctx context.Context) (tools []Tool, rejected []error, err error) {
	cursor := ""
	seen := map[string]bool{}
	for page := 0; ; page++ {
		if page >= s.cfg.maxPages() {
			return nil, nil, errf(CodeLimit, s.cfg.Name, "tools/list exceeded %d pages", s.cfg.maxPages())
		}
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var res struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}
		if err := s.call(ctx, "tools/list", params, &res); err != nil {
			return nil, nil, err
		}
		for _, raw := range res.Tools {
			t, verr := validateTool(raw)
			if verr == nil && seen[t.Name] {
				verr = fmt.Errorf("duplicate tool %q", t.Name)
			}
			if verr != nil {
				rejected = append(rejected, &Error{Code: CodeSchema, Server: s.cfg.Name, Tool: t.Name, Err: verr})
				continue
			}
			seen[t.Name] = true
			tools = append(tools, t)
		}
		if res.NextCursor == "" {
			s.stale.Store(false)
			return tools, rejected, nil
		}
		if res.NextCursor == cursor {
			return nil, nil, errf(CodeProtocol, s.cfg.Name, "tools/list cursor did not advance")
		}
		cursor = res.NextCursor
	}
}

// validateTool enforces the parts of the tool definition the client relies on.
func validateTool(raw json.RawMessage) (Tool, error) {
	var t Tool
	if err := json.Unmarshal(raw, &t); err != nil {
		return t, err
	}
	if !toolName.MatchString(t.Name) {
		return t, fmt.Errorf("invalid tool name %q", t.Name)
	}
	if err := checkObjectSchema(t.InputSchema, true); err != nil {
		return t, fmt.Errorf("inputSchema: %w", err)
	}
	if err := checkObjectSchema(t.OutputSchema, false); err != nil {
		return t, fmt.Errorf("outputSchema: %w", err)
	}
	return t, nil
}

func checkObjectSchema(raw json.RawMessage, required bool) error {
	if len(raw) == 0 {
		if required {
			return errors.New("missing")
		}
		return nil
	}
	var s map[string]any
	if err := json.Unmarshal(raw, &s); err != nil {
		return errors.New("not a JSON object")
	}
	if s["type"] != "object" {
		return errors.New(`type must be "object"`)
	}
	if p, ok := s["properties"]; ok {
		if _, ok := p.(map[string]any); !ok {
			return errors.New("properties must be an object")
		}
	}
	if r, ok := s["required"]; ok {
		if _, ok := r.([]any); !ok {
			return errors.New("required must be an array")
		}
	}
	return nil
}

// validateArgs checks call arguments against the required/properties part of
// the input schema (full JSON Schema validation is out of scope).
func validateArgs(schema json.RawMessage, args map[string]any) error {
	var s struct {
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		return err
	}
	for _, r := range s.Required {
		if _, ok := args[r]; !ok {
			return fmt.Errorf("missing required argument %q", r)
		}
	}
	if s.AdditionalProperties != nil && !*s.AdditionalProperties {
		for k := range args {
			if _, ok := s.Properties[k]; !ok {
				return fmt.Errorf("unexpected argument %q", k)
			}
		}
	}
	return nil
}
