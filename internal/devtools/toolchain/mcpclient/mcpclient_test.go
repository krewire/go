package mcpclient

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/internal/devtools/toolchain/contract"
	"pkg.krewire.com/go/internal/devtools/toolchain/policy"
)

const secretToken = "s3cr3t-token-value"

func lookup(name string) (string, bool) {
	if name == "TEST_API_TOKEN" {
		return secretToken, true
	}
	return "", false
}

func stdioServer(mode string) ServerConfig {
	return ServerConfig{Name: "fake", Enabled: true, Transport: "stdio", Command: os.Args[0], Args: []string{"-test.run=^$"},
		Env:   map[string]string{"MCPFAKE": "1", "MCPFAKE_MODE": mode, "API_TOKEN": "${env:TEST_API_TOKEN}"},
		Tools: ToolPolicy{Allow: []string{"echo", "delete_all", "slow", "big", "broken"}}}
}

func manager(t *testing.T, opts Options, servers ...ServerConfig) *Manager {
	t.Helper()
	opts.LookupEnv = lookup
	m, err := New(Config{Schema: ConfigSchema, Servers: servers}, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	return m
}

func wantCode(t *testing.T, err error, code Code) {
	t.Helper()
	if CodeOf(err) != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func TestConfigValidation(t *testing.T) {
	good := `{"schema":"krewire.mcp-clients/v1","servers":[{"name":"gh","enabled":true,"transport":"http",
	  "url":"https://mcp.example.com/mcp","headers":{"Authorization":"Bearer ${env:GH_TOKEN}"},
	  "tools":{"allow":["search"],"sensitive":["*"]},"timeouts":{"call":"5s"}}]}`
	c, err := ParseConfig([]byte(good))
	if err != nil || c.Servers[0].callTimeout() != 5*time.Second {
		t.Fatalf("good config: %v", err)
	}
	for name, doc := range map[string]string{
		"unknown field":  `{"schema":"krewire.mcp-clients/v1","servers":[],"extra":1}`,
		"schema":         `{"schema":"v0","servers":[]}`,
		"literal secret": strings.Replace(good, "${env:GH_TOKEN}", "abc123", 1),
		"plain http":     strings.Replace(good, "https://mcp.example.com", "http://mcp.example.com", 1),
		"legacy sse":     strings.Replace(good, `"transport":"http"`, `"transport":"sse"`, 1),
		"no allowlist":   strings.Replace(good, `"allow":["search"],`, ``, 1),
		"bad name":       strings.Replace(good, `"name":"gh"`, `"name":"GH Server"`, 1),
	} {
		if _, err := ParseConfig([]byte(doc)); CodeOf(err) != CodeConfig {
			t.Errorf("%s: err = %v, want config error", name, err)
		}
	}
	if _, err := New(Config{Schema: ConfigSchema, Servers: []ServerConfig{stdioServer("")}},
		Options{LookupEnv: func(string) (string, bool) { return "", false }}); CodeOf(err) != CodeConfig {
		t.Fatalf("missing env ref: %v", err)
	}
}

func TestDiscoverCallRedactsAndNamespaces(t *testing.T) {
	var mu sync.Mutex
	var events []Event
	m := manager(t, Options{Observer: func(e Event) { mu.Lock(); events = append(events, e); mu.Unlock() }}, stdioServer("paginate"))
	tools, rejected, err := m.Discover(context.Background())
	if err != nil || len(rejected) != 0 {
		t.Fatal(err, rejected)
	}
	var names []string
	for _, d := range tools {
		names = append(names, d.Name)
	}
	if got := strings.Join(names, " "); got != "mcp__fake__big mcp__fake__delete_all mcp__fake__echo mcp__fake__slow" {
		t.Fatalf("tools = %s (hidden must not be exposed; pagination must list all)", got)
	}
	res, err := m.Call(context.Background(), "mcp__fake__echo", map[string]any{"text": "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Content[0].Text != "hi token=[REDACTED_SECRET]" || strings.Contains(string(res.StructuredContent), secretToken) {
		t.Fatalf("result not redacted: %+v %s", res.Content, res.StructuredContent)
	}
	var sc map[string]string
	if json.Unmarshal(res.StructuredContent, &sc) != nil || sc["echo"] != "hi" {
		t.Fatalf("structured content lost: %s", res.StructuredContent)
	}
	b, _ := json.Marshal(events)
	if strings.Contains(string(b), secretToken) || !strings.Contains(string(b), `"kind":"call"`) {
		t.Fatalf("events: %s", b)
	}
}

func TestHandshakeFailures(t *testing.T) {
	for mode, code := range map[string]Code{"badversion": CodeUnsupportedVersion, "notools": CodeCapability} {
		m := manager(t, Options{}, stdioServer(mode))
		_, _, err := m.Discover(context.Background())
		wantCode(t, err, code)
	}
	bad := stdioServer("")
	bad.Command = "/nonexistent/mcp-server"
	_, _, err := manager(t, Options{}, bad).Discover(context.Background())
	wantCode(t, err, CodeTransport)
}

func TestSchemaValidation(t *testing.T) {
	m := manager(t, Options{}, stdioServer("badschema"))
	tools, rejected, err := m.Discover(context.Background())
	if err != nil || len(rejected) != 1 || !strings.Contains(rejected[0].Error(), "broken") {
		t.Fatalf("rejected = %v, err = %v", rejected, err)
	}
	for _, d := range tools {
		if d.Tool == "broken" {
			t.Fatal("invalid tool exposed")
		}
	}
	_, err = m.Call(context.Background(), "mcp__fake__echo", map[string]any{})
	wantCode(t, err, CodeSchema)
}

func TestPolicyAndApproval(t *testing.T) {
	ctx := context.Background()
	m := manager(t, Options{}, stdioServer(""))
	if _, _, err := m.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := m.Call(ctx, "mcp__fake__delete_all", nil) // destructive annotation, no approver
	wantCode(t, err, CodeApprovalRequired)
	_, err = m.Call(ctx, "mcp__fake__hidden", nil) // not allowlisted, never exposed
	wantCode(t, err, CodeUnknownTool)
	_, err = m.Call(ctx, "echo", map[string]any{"text": "x"}) // un-namespaced name
	wantCode(t, err, CodeUnknownTool)

	// Signed approvals bound to server, tool, and exact arguments.
	const secret = "approval-secret-for-tests"
	args := map[string]any{"confirm": true}
	rec, err := policy.Sign("alice", ApprovalScope("fake", "delete_all", args), secret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cfg := stdioServer("")
	cfg.Tools.Sensitive = []string{"echo"} // config can require approval for a read-only tool
	m2 := manager(t, Options{Approver: SignedApprover(secret, []string{"alice"},
		func() []contract.ApprovalRecord { return []contract.ApprovalRecord{rec} })}, cfg)
	if _, _, err := m2.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m2.Call(ctx, "mcp__fake__delete_all", args); err != nil {
		t.Fatalf("approved call: %v", err)
	}
	_, err = m2.Call(ctx, "mcp__fake__delete_all", map[string]any{"confirm": "other"})
	wantCode(t, err, CodeApprovalRequired)
	_, err = m2.Call(ctx, "mcp__fake__echo", map[string]any{"text": "x"})
	wantCode(t, err, CodeApprovalRequired)
}

func TestCollisionWithReservedName(t *testing.T) {
	m := manager(t, Options{Reserved: []string{"mcp__fake__echo"}}, stdioServer(""))
	_, _, err := m.Discover(context.Background())
	wantCode(t, err, CodeCollision)
}

func TestToolListChanged(t *testing.T) {
	ctx := context.Background()
	m := manager(t, Options{}, stdioServer("changed"))
	if _, _, err := m.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Call(ctx, "mcp__fake__echo", map[string]any{"text": "a"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, err := m.Call(ctx, "mcp__fake__echo", map[string]any{"text": "b"})
		if CodeOf(err) == CodeUnknownTool {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("stale tool list was not detected")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, _, err := m.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Call(ctx, "mcp__fake__echo", map[string]any{"text": "c"}); err != nil {
		t.Fatalf("after rediscovery: %v", err)
	}
}

func TestLimitsTimeoutsAndFailures(t *testing.T) {
	ctx := context.Background()
	cfg := stdioServer("")
	cfg.Timeout.Call = Duration(300 * time.Millisecond)
	cfg.Limits = Limits{MaxResponseBytes: 64 << 10, MaxConcurrency: 1}
	m := manager(t, Options{}, cfg)
	if _, _, err := m.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := m.Call(ctx, "mcp__fake__slow", nil)
	wantCode(t, err, CodeTimeout)

	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	_, err = m.Call(cctx, "mcp__fake__slow", nil)
	wantCode(t, err, CodeCanceled)

	done := make(chan struct{})
	go func() { m.Call(ctx, "mcp__fake__slow", nil); close(done) }()
	time.Sleep(50 * time.Millisecond)
	_, err = m.Call(ctx, "mcp__fake__echo", map[string]any{"text": "x"})
	wantCode(t, err, CodeLimit) // concurrency
	<-done

	_, err = m.Call(ctx, "mcp__fake__big", nil)
	wantCode(t, err, CodeLimit) // response size

	for mode, code := range map[string]Code{"crash": CodeTransport, "malformed": CodeProtocol, "fail": CodeServer} {
		m := manager(t, Options{}, stdioServer(mode))
		if _, _, err := m.Discover(ctx); err != nil {
			t.Fatal(err)
		}
		_, err := m.Call(ctx, "mcp__fake__echo", map[string]any{"text": "x"})
		wantCode(t, err, code)
		if strings.Contains(err.Error(), secretToken) {
			t.Fatalf("%s: error leaks secret: %v", mode, err)
		}
	}
}

func TestConfigFrozenAndCleanShutdown(t *testing.T) {
	ctx := context.Background()
	cfg := Config{Schema: ConfigSchema, Servers: []ServerConfig{stdioServer("")}}
	m, err := New(cfg, Options{LookupEnv: lookup})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Servers[0].Tools.Allow[0] = "hidden" // caller mutates its copy afterwards
	if _, _, err := m.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Call(ctx, "mcp__fake__echo", map[string]any{"text": "x"}); err != nil {
		t.Fatalf("frozen config changed: %v", err)
	}
	sess := m.servers["fake"].sess
	m.Close()
	select {
	case <-sess.tr.done():
	case <-time.After(5 * time.Second):
		t.Fatal("server process not stopped")
	}
	_, err = m.Call(ctx, "mcp__fake__echo", map[string]any{"text": "x"})
	wantCode(t, err, CodeClosed)
	disabled := stdioServer("")
	disabled.Enabled = false
	if tools, _, err := manager(t, Options{}, disabled).Discover(ctx); err != nil || len(tools) != 0 {
		t.Fatalf("disabled server used: %v %v", tools, err)
	}
}

func TestStreamableHTTP(t *testing.T) {
	for _, mode := range []string{"", "sse"} {
		h := newHTTPFake(t, mode)
		cfg := ServerConfig{Name: "web", Enabled: true, Transport: "http", URL: h.srv.URL + "/mcp",
			Headers: map[string]string{"Authorization": "Bearer ${env:TEST_API_TOKEN}"},
			Tools:   ToolPolicy{Allow: []string{"*"}}}
		m := manager(t, Options{}, cfg)
		tools, _, err := m.Discover(context.Background())
		if err != nil || len(tools) != 5 {
			t.Fatalf("%q: discover %v %d", mode, err, len(tools))
		}
		res, err := m.Call(context.Background(), "mcp__web__echo", map[string]any{"text": "hi"})
		if err != nil || res.Content[0].Text != "hi token=[REDACTED_SECRET]" {
			t.Fatalf("%q: call %v %+v", mode, err, res)
		}
		m.Close()
		h.mu.Lock()
		if !h.deleted || h.versions[0] != "" || h.versions[len(h.versions)-1] != "2025-06-18" || h.auth[0] != "Bearer "+secretToken {
			t.Fatalf("%q: deleted=%v versions=%v", mode, h.deleted, h.versions)
		}
		h.mu.Unlock()
	}
}
