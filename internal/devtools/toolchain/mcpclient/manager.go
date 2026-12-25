package mcpclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/internal/devtools/toolchain/policy"
)

// NamespacePrefix starts every exposed tool name: mcp__<server>__<tool>.
const NamespacePrefix = "mcp__"

// Descriptor is an exposed remote tool, ready to register in an agent tool
// registry.
type Descriptor struct {
	Name        string          `json:"name"` // namespaced, unique
	Server      string          `json:"server"`
	Tool        string          `json:"tool"` // name on the server
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Sensitive   bool            `json:"sensitive"` // every call needs approval
}

// ApprovalRequest is passed to the Approver before a sensitive call.
type ApprovalRequest struct {
	Name      string         // namespaced tool name
	Server    string         // server name
	Tool      string         // remote tool name
	Arguments map[string]any // redacted copy
	Scope     string         // stable scope: mcp:<server>:<tool>:<sha256(args)>
	Reason    string         // why approval is needed
}

// Approver decides sensitive calls. Return nil to approve. A nil Approver
// denies every sensitive call with CodeApprovalRequired.
type Approver func(ctx context.Context, req ApprovalRequest) error

// Event is emitted for every discovery and call; all strings are redacted.
type Event struct {
	Time     time.Time     `json:"time"`
	Kind     string        `json:"kind"` // "discover", "call", "denied"
	Server   string        `json:"server"`
	Tool     string        `json:"tool,omitempty"`
	Approved bool          `json:"approved,omitempty"`
	Duration time.Duration `json:"duration"`
	Code     Code          `json:"code,omitempty"`
	Detail   string        `json:"detail,omitempty"`
}

// Options configure a Manager.
type Options struct {
	Approver Approver
	Observer func(Event)
	// Reserved names (built-in agent tools) that remote tools must not shadow.
	Reserved []string
	// LookupEnv resolves ${env:NAME} references; default os.LookupEnv.
	LookupEnv func(string) (string, bool)
	// BasePath is the PATH given to stdio servers; default "/usr/bin:/bin".
	BasePath string
}

// Manager owns the configured servers. Its configuration is copied at
// construction and cannot be changed afterwards.
type Manager struct {
	opts    Options
	servers map[string]*server
	order   []string
	secrets []string

	mu     sync.Mutex
	tools  map[string]Descriptor
	closed bool
}

type server struct {
	cfg     ServerConfig
	env     []string
	headers map[string]string
	sem     chan struct{}

	mu   sync.Mutex
	sess *session
	defs map[string]Tool
}

// New validates cfg and prepares (but does not start) every enabled server.
func New(cfg Config, opts Options) (*Manager, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if opts.LookupEnv == nil {
		opts.LookupEnv = os.LookupEnv
	}
	if opts.BasePath == "" {
		opts.BasePath = "/usr/bin:/bin"
	}
	m := &Manager{opts: opts, servers: map[string]*server{}, tools: map[string]Descriptor{}}
	for _, sc := range cfg.Servers {
		if !sc.Enabled {
			continue
		}
		sc = cloneServer(sc)
		srv := &server{cfg: sc, headers: map[string]string{}, sem: make(chan struct{}, sc.maxConcurrency())}
		srv.env = []string{"PATH=" + opts.BasePath}
		for _, k := range sortedKeys(sc.Env) {
			v, sec, err := resolve(sc.Env[k], opts.LookupEnv)
			if err != nil {
				return nil, &Error{Code: CodeConfig, Server: sc.Name, Msg: "env " + k, Err: err}
			}
			srv.env = append(srv.env, k+"="+v)
			m.secrets = append(m.secrets, sec...)
		}
		for k, v := range sc.Headers {
			rv, sec, err := resolve(v, opts.LookupEnv)
			if err != nil {
				return nil, &Error{Code: CodeConfig, Server: sc.Name, Msg: "header " + k, Err: err}
			}
			srv.headers[k] = rv
			m.secrets = append(m.secrets, sec...)
		}
		m.servers[sc.Name] = srv
		m.order = append(m.order, sc.Name)
	}
	sort.Strings(m.order)
	return m, nil
}

func cloneServer(s ServerConfig) ServerConfig {
	c := s
	c.Args = append([]string(nil), s.Args...)
	c.Tools.Allow = append([]string(nil), s.Tools.Allow...)
	c.Tools.Sensitive = append([]string(nil), s.Tools.Sensitive...)
	c.Env, c.Headers = map[string]string{}, map[string]string{}
	for k, v := range s.Env {
		c.Env[k] = v
	}
	for k, v := range s.Headers {
		c.Headers[k] = v
	}
	return c
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Redact removes configured credentials and sensitive patterns from s and
// truncates it to max bytes (0 = no limit).
func (m *Manager) Redact(s string, max int) string { return policy.Redact(s, max, m.secrets...) }

func (m *Manager) emit(e Event) {
	if m.opts.Observer != nil {
		e.Time = time.Now().UTC()
		e.Detail = m.Redact(e.Detail, 2048)
		m.opts.Observer(e)
	}
}

// Name returns the namespaced name for a server tool.
func Name(server, tool string) string { return NamespacePrefix + server + "__" + tool }

func (m *Manager) connect(ctx context.Context, srv *server) (*session, error) {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.sess != nil {
		select {
		case <-srv.sess.tr.done():
			srv.sess = nil // disconnected: reconnect below
		default:
			return srv.sess, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, srv.cfg.connectTimeout())
	defer cancel()
	s := &session{cfg: srv.cfg, pending: map[string]chan reply{}}
	var err error
	switch srv.cfg.Transport {
	case "stdio":
		s.tr, err = newStdio(ctx, srv.cfg, srv.env, srv.cfg.maxResponse(), s.deliver)
	case "http":
		s.tr = newHTTP(srv.cfg, srv.headers, srv.cfg.maxResponse(), s.deliver)
	}
	if err != nil {
		return nil, &Error{Code: CodeTransport, Server: srv.cfg.Name, Msg: "start", Err: errors.New(m.Redact(err.Error(), 512))}
	}
	if err := s.initialize(ctx); err != nil {
		s.tr.close()
		return nil, err
	}
	srv.sess = s
	return s, nil
}

// Discover connects to every enabled server, lists its tools, and rebuilds
// the exposed tool set. Tools not on the server's allowlist are never
// exposed; definitions failing validation are returned in rejected. A name
// collision with a reserved name or another server is an error.
func (m *Manager) Discover(ctx context.Context) (tools []Descriptor, rejected []error, err error) {
	if m.isClosed() {
		return nil, nil, &Error{Code: CodeClosed}
	}
	next := map[string]Descriptor{}
	for _, r := range m.opts.Reserved {
		next[r] = Descriptor{Name: r}
	}
	for _, name := range m.order {
		srv := m.servers[name]
		start := time.Now()
		sess, err := m.connect(ctx, srv)
		if err != nil {
			m.emit(Event{Kind: "discover", Server: name, Duration: time.Since(start), Code: CodeOf(err), Detail: err.Error()})
			return nil, nil, err
		}
		lctx, cancel := context.WithTimeout(ctx, srv.cfg.callTimeout())
		defs, rej, err := sess.listTools(lctx)
		cancel()
		if err != nil {
			return nil, nil, err
		}
		rejected = append(rejected, rej...)
		srv.mu.Lock()
		srv.defs = map[string]Tool{}
		for _, t := range defs {
			srv.defs[t.Name] = t
			if !srv.cfg.Tools.allows(t.Name) {
				continue
			}
			d := Descriptor{Name: Name(name, t.Name), Server: name, Tool: t.Name, Description: t.Description,
				InputSchema: t.InputSchema, Sensitive: needsApproval(srv.cfg.Tools, t)}
			if _, dup := next[d.Name]; dup {
				srv.mu.Unlock()
				return nil, nil, &Error{Code: CodeCollision, Server: name, Tool: t.Name, Msg: d.Name + " is already taken"}
			}
			next[d.Name] = d
		}
		srv.mu.Unlock()
		m.emit(Event{Kind: "discover", Server: name, Duration: time.Since(start)})
	}
	for _, r := range m.opts.Reserved {
		delete(next, r)
	}
	m.mu.Lock()
	m.tools = next
	m.mu.Unlock()
	for _, d := range next {
		tools = append(tools, d)
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return tools, rejected, nil
}

// needsApproval: configured sensitive tools, plus tools whose annotations
// say they may modify state. Annotations can only add restrictions.
func needsApproval(p ToolPolicy, t Tool) bool {
	if p.sensitive(t.Name) {
		return true
	}
	a := t.Annotations
	if a == nil {
		return false
	}
	return (a.DestructiveHint != nil && *a.DestructiveHint) || (a.ReadOnlyHint != nil && !*a.ReadOnlyHint)
}

// Tools returns the currently exposed tools.
func (m *Manager) Tools() []Descriptor {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Descriptor, 0, len(m.tools))
	for _, d := range m.tools {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ApprovalScope is the scope string a call's approval is bound to.
func ApprovalScope(server, tool string, args map[string]any) string {
	b, _ := json.Marshal(args) // map keys are sorted: deterministic
	sum := sha256.Sum256(b)
	return "mcp:" + server + ":" + tool + ":" + hex.EncodeToString(sum[:])
}

// Call invokes an exposed tool by its namespaced name. Policy runs before
// any traffic: the tool must be exposed (configured, enabled, allowlisted,
// discovered and not stale), arguments must satisfy the input schema, and
// sensitive tools need the Approver's consent. The result's text is
// redacted and size-limited.
func (m *Manager) Call(ctx context.Context, name string, args map[string]any) (*Result, error) {
	if m.isClosed() {
		return nil, &Error{Code: CodeClosed}
	}
	if args == nil {
		args = map[string]any{}
	}
	m.mu.Lock()
	d, ok := m.tools[name]
	m.mu.Unlock()
	if !ok || !strings.HasPrefix(name, NamespacePrefix) {
		m.emit(Event{Kind: "denied", Tool: name, Code: CodeUnknownTool})
		return nil, &Error{Code: CodeUnknownTool, Tool: name, Msg: "not an exposed MCP tool"}
	}
	srv := m.servers[d.Server]
	deny := func(code Code, msg string) (*Result, error) {
		m.emit(Event{Kind: "denied", Server: d.Server, Tool: d.Tool, Code: code, Detail: msg})
		return nil, &Error{Code: code, Server: d.Server, Tool: d.Tool, Msg: msg}
	}
	srv.mu.Lock()
	sess := srv.sess
	srv.mu.Unlock()
	if sess != nil && sess.stale.Load() {
		return deny(CodeUnknownTool, "tool list changed on the server; run Discover again")
	}
	if !srv.cfg.Tools.allows(d.Tool) {
		return deny(CodeDenied, "tool is not on the allowlist")
	}
	if err := validateArgs(d.InputSchema, args); err != nil {
		return deny(CodeSchema, err.Error())
	}
	approved := false
	if d.Sensitive {
		req := ApprovalRequest{Name: name, Server: d.Server, Tool: d.Tool, Arguments: m.redactValue(args).(map[string]any),
			Scope: ApprovalScope(d.Server, d.Tool, args), Reason: "sensitive or state-modifying tool"}
		if m.opts.Approver == nil {
			return deny(CodeApprovalRequired, "no approver configured for sensitive tool")
		}
		if err := m.opts.Approver(ctx, req); err != nil {
			return deny(CodeApprovalRequired, err.Error())
		}
		approved = true
	}
	select {
	case srv.sem <- struct{}{}:
		defer func() { <-srv.sem }()
	default:
		return deny(CodeLimit, "max_concurrency reached")
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, srv.cfg.callTimeout())
	defer cancel()
	res, err := m.call(ctx, srv, d.Tool, args)
	ev := Event{Kind: "call", Server: d.Server, Tool: d.Tool, Approved: approved, Duration: time.Since(start), Code: CodeOf(err)}
	if err != nil {
		ev.Detail = err.Error()
	}
	m.emit(ev)
	return res, err
}

func (m *Manager) call(ctx context.Context, srv *server, tool string, args map[string]any) (*Result, error) {
	sess, err := m.connect(ctx, srv)
	if err != nil {
		return nil, err
	}
	var res Result
	if err := sess.call(ctx, "tools/call", map[string]any{"name": tool, "arguments": args}, &res); err != nil {
		var e *Error
		if errors.As(err, &e) {
			e.Tool = tool
			e.Msg = m.Redact(e.Msg, 1024)
		}
		return nil, err
	}
	for i := range res.Content {
		res.Content[i].Text = m.Redact(res.Content[i].Text, srv.cfg.maxOutput())
	}
	if len(res.StructuredContent) > 0 {
		var v any
		if err := json.Unmarshal(res.StructuredContent, &v); err != nil {
			return nil, &Error{Code: CodeProtocol, Server: srv.cfg.Name, Tool: tool, Msg: "structuredContent", Err: err}
		}
		res.StructuredContent, _ = json.Marshal(m.redactValue(v))
	}
	return &res, nil
}

// redactValue returns a copy of v with every string redacted.
func (m *Manager) redactValue(v any) any {
	switch t := v.(type) {
	case string:
		return m.Redact(t, 0)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = m.redactValue(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = m.redactValue(x)
		}
		return out
	}
	return v
}

func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

// Close shuts down every server session. The Manager cannot be reused.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	m.tools = map[string]Descriptor{}
	m.mu.Unlock()
	for _, name := range m.order {
		srv := m.servers[name]
		srv.mu.Lock()
		if srv.sess != nil {
			srv.sess.tr.close()
			srv.sess = nil
		}
		srv.mu.Unlock()
	}
	return nil
}
