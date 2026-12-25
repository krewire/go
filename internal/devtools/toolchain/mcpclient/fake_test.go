package mcpclient

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The fake MCP server runs in-process for HTTP and as a re-executed test
// binary (MCPFAKE=1) for stdio. MCPFAKE_MODE is a comma list of behaviours.

func TestMain(m *testing.M) {
	if os.Getenv("MCPFAKE") == "1" {
		runFakeStdio(os.Getenv("MCPFAKE_MODE"))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fake struct {
	mode  map[string]bool
	mu    sync.Mutex
	calls int
}

func newFake(mode string) *fake {
	f := &fake{mode: map[string]bool{}}
	for _, m := range strings.Split(mode, ",") {
		f.mode[m] = true
	}
	return f
}

var fakeTools = []map[string]any{
	{"name": "echo", "description": "echo text", "inputSchema": map[string]any{"type": "object",
		"properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}}},
	{"name": "delete_all", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"destructiveHint": true}},
	{"name": "slow", "inputSchema": map[string]any{"type": "object"}},
	{"name": "big", "inputSchema": map[string]any{"type": "object"}},
	{"name": "hidden", "inputSchema": map[string]any{"type": "object"}},
}

// handle answers one request; out receives every message to send.
func (f *fake) handle(m message, out func(any)) {
	reply := func(result any) { out(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result}) }
	switch m.Method {
	case "initialize":
		v := "2025-06-18"
		if f.mode["badversion"] {
			v = "1999-01-01"
		}
		caps := map[string]any{"tools": map[string]any{"listChanged": true}}
		if f.mode["notools"] {
			caps = map[string]any{}
		}
		reply(map[string]any{"protocolVersion": v, "capabilities": caps, "serverInfo": map[string]string{"name": "fake"}})
	case "tools/list":
		tools := append([]map[string]any{}, fakeTools...)
		if f.mode["badschema"] {
			tools = append(tools, map[string]any{"name": "broken", "inputSchema": map[string]any{"type": "string"}})
		}
		if !f.mode["paginate"] {
			reply(map[string]any{"tools": tools})
			return
		}
		var p struct{ Cursor string }
		json.Unmarshal(m.Params, &p)
		start := 0
		fmt.Sscanf(p.Cursor, "page-%d", &start)
		end := min(start+2, len(tools))
		res := map[string]any{"tools": tools[start:end]}
		if end < len(tools) {
			res["nextCursor"] = fmt.Sprintf("page-%d", end)
		}
		reply(res)
	case "tools/call":
		var p struct {
			Name      string
			Arguments map[string]any
		}
		json.Unmarshal(m.Params, &p)
		f.mu.Lock()
		f.calls++
		f.mu.Unlock()
		switch {
		case f.mode["crash"]:
			os.Exit(3)
		case f.mode["malformed"]:
			out(json.RawMessage(`{not json`))
			return
		case p.Name == "slow":
			time.Sleep(3 * time.Second)
		case p.Name == "big":
			reply(map[string]any{"content": []map[string]any{{"type": "text", "text": strings.Repeat("x", 200<<10)}}})
			return
		case p.Name == "echo" && f.mode["fail"]:
			out(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32000, "message": "boom " + os.Getenv("API_TOKEN")}})
			return
		}
		tok := os.Getenv("API_TOKEN")
		if tok == "" {
			tok = "s3cr3t-token-value" // HTTP fake: header secret
		}
		text, _ := p.Arguments["text"].(string)
		reply(map[string]any{
			"content":           []map[string]any{{"type": "text", "text": text + " token=" + tok}},
			"structuredContent": map[string]any{"echo": text, "token": tok},
		})
		if f.mode["changed"] {
			out(map[string]any{"jsonrpc": "2.0", "method": "notifications/tools/list_changed"})
		}
	}
}

func runFakeStdio(mode string) {
	f := newFake(mode)
	var wmu sync.Mutex
	out := func(v any) {
		b, ok := v.(json.RawMessage)
		if !ok {
			b, _ = json.Marshal(v)
		}
		wmu.Lock()
		os.Stdout.Write(append(b, '\n'))
		wmu.Unlock()
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m message
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Method == "" || len(m.ID) == 0 {
			continue
		}
		go f.handle(m, out)
	}
}

// httpFake serves Streamable HTTP; with mode "sse" responses are SSE.
type httpFake struct {
	*fake
	srv      *httptest.Server
	mu       sync.Mutex
	versions []string
	deleted  bool
	auth     []string
}

func newHTTPFake(t *testing.T, mode string) *httpFake {
	h := &httpFake{fake: newFake(mode)}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.auth = append(h.auth, r.Header.Get("Authorization"))
		if r.Method == http.MethodDelete {
			h.deleted = r.Header.Get("Mcp-Session-Id") == "sess-1"
			h.mu.Unlock()
			return
		}
		h.versions = append(h.versions, r.Header.Get("MCP-Protocol-Version"))
		h.mu.Unlock()
		var m message
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			http.Error(w, "bad", 400)
			return
		}
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if m.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "sess-1")
		} else if r.Header.Get("Mcp-Session-Id") != "sess-1" {
			http.Error(w, "no session", 400)
			return
		}
		var msgs [][]byte
		h.handle(m, func(v any) { b, _ := json.Marshal(v); msgs = append(msgs, b) })
		if h.mode["sse"] {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, b := range msgs {
				fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(msgs[0])
	}))
	t.Cleanup(h.srv.Close)
	return h
}
