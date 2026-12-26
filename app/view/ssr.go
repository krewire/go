package view

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// DefaultSSRTimeout bounds external SSR requests and subprocess execution.
const DefaultSSRTimeout = 5 * time.Second

// DefaultSSRMaxBytes bounds external SSR response payloads to prevent unbounded memory use.
const DefaultSSRMaxBytes = 4 << 20 // 4 MiB

// SSRFunc renders a View via an external server-side rendering engine.
type SSRFunc func(ctx context.Context, view View) (RenderResult, error)

// SSRRequest is the JSON wire envelope sent to HTTP or command SSR adapters.
type SSRRequest struct {
	Engine   string            `json:"engine"`
	Name     string            `json:"name"`
	Layout   string            `json:"layout,omitempty"`
	Props    map[string]any    `json:"props,omitempty"`
	Data     any               `json:"data,omitempty"`
	Refresh  RefreshMode       `json:"refresh,omitempty"`
	Fragment string            `json:"fragment,omitempty"`
	Meta     map[string]string `json:"meta,omitempty"`
}

// SSRResponse is the JSON wire envelope returned by HTTP or command SSR adapters.
type SSRResponse struct {
	HTML        string            `json:"html"`
	ContentType string            `json:"content_type,omitempty"`
	State       any               `json:"state,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
}

func toSSRRequest(engine string, view View) SSRRequest {
	eng := strings.ToLower(strings.TrimSpace(engine))
	if eng == "" {
		eng = strings.ToLower(strings.TrimSpace(view.Engine))
	}
	if eng == "" {
		eng = DetectEngine(view.Name)
	}
	return SSRRequest{
		Engine:   eng,
		Name:     view.Name,
		Layout:   view.Layout,
		Props:    view.Props,
		Data:     view.Data,
		Refresh:  defaultRefresh(view.Refresh),
		Fragment: view.Fragment,
		Meta:     view.Meta,
	}
}

func decodeSSRPayload(raw []byte, contentType string, view View) (RenderResult, error) {
	refresh := defaultRefresh(view.Refresh)
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if strings.Contains(ct, "text/html") || (!strings.Contains(ct, "json") && len(raw) > 0 && raw[0] == '<') {
		return RenderResult{
			HTML:        string(raw),
			ContentType: "text/html; charset=utf-8",
			State:       view.Props,
			Refresh:     refresh,
			Fragment:    view.Fragment,
		}, nil
	}
	var resp SSRResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return RenderResult{}, fmt.Errorf("ui: decode SSR response for %q: %w", view.Name, err)
	}
	outCT := resp.ContentType
	if outCT == "" {
		outCT = "text/html; charset=utf-8"
	}
	return RenderResult{
		HTML:        resp.HTML,
		ContentType: outCT,
		State:       resp.State,
		Headers:     resp.Headers,
		Refresh:     refresh,
		Fragment:    view.Fragment,
	}, nil
}

// HTTPSSRAdapter delegates server-side rendering to an external HTTP SSR worker
// (e.g. Node/Bun/Deno for .vue/.jsx/.tsx/.astro/.svelte or PHP/Octane for .blade.php/.livewire).
type HTTPSSRAdapter struct {
	Endpoint string
	Client   *http.Client
	Headers  map[string]string
	Timeout  time.Duration
	MaxBytes int64
}

// NewHTTPSSRAdapter constructs an HTTPSSRAdapter targeting endpoint.
func NewHTTPSSRAdapter(endpoint string) *HTTPSSRAdapter {
	return &HTTPSSRAdapter{
		Endpoint: strings.TrimSpace(endpoint),
		Timeout:  DefaultSSRTimeout,
		MaxBytes: DefaultSSRMaxBytes,
	}
}

// Render posts view as SSRRequest JSON to Endpoint and returns the decoded RenderResult.
func (a *HTTPSSRAdapter) Render(ctx context.Context, view View) (RenderResult, error) {
	if a == nil || a.Endpoint == "" {
		return RenderResult{}, fmt.Errorf("ui: HTTP SSR adapter endpoint is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = DefaultSSRTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	payload, err := json.Marshal(toSSRRequest(view.Engine, view))
	if err != nil {
		return RenderResult{}, fmt.Errorf("ui: marshal SSR request for %q: %w", view.Name, err)
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, a.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return RenderResult{}, fmt.Errorf("ui: build SSR request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/html")
	for k, v := range a.Headers {
		req.Header.Set(k, v)
	}

	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return RenderResult{}, fmt.Errorf("ui: SSR request to %s failed: %w", a.Endpoint, err)
	}
	defer resp.Body.Close()

	maxBytes := a.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultSSRMaxBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return RenderResult{}, fmt.Errorf("ui: read SSR response: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return RenderResult{}, fmt.Errorf("ui: SSR response exceeded %d bytes", maxBytes)
	}
	if resp.StatusCode >= 400 {
		return RenderResult{}, fmt.Errorf("ui: SSR endpoint returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return decodeSSRPayload(body, resp.Header.Get("Content-Type"), view)
}

// CommandSSRAdapter invokes a local runtime binary directly (without a shell)
// passing SSRRequest JSON over stdin and reading SSRResponse JSON or HTML from stdout.
type CommandSSRAdapter struct {
	Binary   string
	Args     []string
	Dir      string
	Env      []string
	Timeout  time.Duration
	MaxBytes int64
}

// NewCommandSSRAdapter constructs a CommandSSRAdapter executing binary with args.
func NewCommandSSRAdapter(binary string, args ...string) *CommandSSRAdapter {
	return &CommandSSRAdapter{
		Binary:   strings.TrimSpace(binary),
		Args:     args,
		Timeout:  DefaultSSRTimeout,
		MaxBytes: DefaultSSRMaxBytes,
	}
}

// Render executes the configured SSR command with bounded timeout and returns the RenderResult.
func (a *CommandSSRAdapter) Render(ctx context.Context, view View) (RenderResult, error) {
	if a == nil || a.Binary == "" {
		return RenderResult{}, fmt.Errorf("ui: command SSR adapter binary is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = DefaultSSRTimeout
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	payload, err := json.Marshal(toSSRRequest(view.Engine, view))
	if err != nil {
		return RenderResult{}, fmt.Errorf("ui: marshal command SSR request for %q: %w", view.Name, err)
	}

	cmd := exec.CommandContext(cmdCtx, a.Binary, a.Args...)
	if a.Dir != "" {
		cmd.Dir = a.Dir
	}
	if len(a.Env) > 0 {
		cmd.Env = a.Env
	}
	cmd.Stdin = bytes.NewReader(payload)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return RenderResult{}, fmt.Errorf("ui: command SSR %q failed: %w: %s", a.Binary, err, errMsg)
		}
		return RenderResult{}, fmt.Errorf("ui: command SSR %q failed: %w", a.Binary, err)
	}

	maxBytes := a.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultSSRMaxBytes
	}
	if int64(stdout.Len()) > maxBytes {
		return RenderResult{}, fmt.Errorf("ui: command SSR response exceeded %d bytes", maxBytes)
	}
	return decodeSSRPayload(stdout.Bytes(), "", view)
}

// AttachSSR binds an SSRFunc to one or more engine names on reg (for example:
// "vue", "jsx", "tsx", "astro", "svelte", "blade", "livewire").
func (reg *RendererRegistry) AttachSSR(ssr SSRFunc, engines ...string) {
	if reg == nil || ssr == nil {
		return
	}
	for _, eng := range engines {
		name := strings.ToLower(strings.TrimSpace(eng))
		switch name {
		case "":
			continue
		case "blade", "blade.php":
			reg.Register(BladeRenderer{SSR: ssr})
		case "livewire":
			reg.Register(LivewireRenderer{SSR: ssr})
		default:
			reg.Register(IslandRenderer{EngineName: name, SSR: ssr})
		}
	}
}
