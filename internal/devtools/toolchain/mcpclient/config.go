package mcpclient

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ConfigSchema is the only accepted configuration schema.
const ConfigSchema = "krewire.mcp-clients/v1"

// Config lists the external MCP servers an agent session may use.
type Config struct {
	Schema  string         `json:"schema"`
	Servers []ServerConfig `json:"servers"`
}

// ServerConfig describes one external MCP server.
type ServerConfig struct {
	Name      string `json:"name"`      // identity and namespace, [a-z0-9-]{1,32}
	Enabled   bool   `json:"enabled"`   // opt-in; disabled servers never start
	Transport string `json:"transport"` // "stdio" or "http"

	Command string            `json:"command,omitempty"` // stdio: executable
	Args    []string          `json:"args,omitempty"`    // stdio: arguments
	Dir     string            `json:"dir,omitempty"`     // stdio: working directory
	Env     map[string]string `json:"env,omitempty"`     // stdio: the only variables the process sees (plus PATH)

	URL     string            `json:"url,omitempty"`     // http: Streamable HTTP endpoint
	Headers map[string]string `json:"headers,omitempty"` // http: e.g. Authorization: "Bearer ${env:TOKEN}"

	Tools   ToolPolicy `json:"tools"`
	Timeout Timeouts   `json:"timeouts"`
	Limits  Limits     `json:"limits"`
}

// ToolPolicy decides which remote tools are exposed and which need approval.
type ToolPolicy struct {
	Allow     []string `json:"allow"`     // exact tool names, or ["*"] for every tool
	Sensitive []string `json:"sensitive"` // tool names (or "*") that always need approval
}

// Timeouts bound connection setup and each call. Zero means the default.
type Timeouts struct {
	Connect Duration `json:"connect"` // default 10s
	Call    Duration `json:"call"`    // default 60s
}

// Limits bound resource use. Zero means the default.
type Limits struct {
	MaxResponseBytes int `json:"max_response_bytes"` // per JSON-RPC message, default 1 MiB
	MaxConcurrency   int `json:"max_concurrency"`    // in-flight calls, default 4
	MaxOutputBytes   int `json:"max_output_bytes"`   // per text content item after redaction, default 64 KiB
	MaxToolPages     int `json:"max_tool_pages"`     // tools/list pages, default 50
}

// Duration is a time.Duration encoded as a Go duration string ("30s").
type Duration time.Duration

// UnmarshalJSON parses "30s"-style strings.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil || v < 0 {
		return fmt.Errorf("invalid duration %q", s)
	}
	*d = Duration(v)
	return nil
}

// MarshalJSON encodes the duration as a string.
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(time.Duration(d).String()) }

func (s ServerConfig) connectTimeout() time.Duration {
	return orDefault(time.Duration(s.Timeout.Connect), 10*time.Second)
}
func (s ServerConfig) callTimeout() time.Duration {
	return orDefault(time.Duration(s.Timeout.Call), 60*time.Second)
}
func (s ServerConfig) maxResponse() int    { return orDefault(s.Limits.MaxResponseBytes, 1<<20) }
func (s ServerConfig) maxConcurrency() int { return orDefault(s.Limits.MaxConcurrency, 4) }
func (s ServerConfig) maxOutput() int      { return orDefault(s.Limits.MaxOutputBytes, 64<<10) }
func (s ServerConfig) maxPages() int       { return orDefault(s.Limits.MaxToolPages, 50) }

func orDefault[T int | time.Duration](v, d T) T {
	if v <= 0 {
		return d
	}
	return v
}

var (
	serverName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	envRef     = regexp.MustCompile(`\$\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)
)

// ParseConfig decodes and validates a configuration document. Unknown
// fields are rejected so typos cannot silently widen or drop policy.
func ParseConfig(data []byte) (Config, error) {
	var c Config
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, &Error{Code: CodeConfig, Msg: "decode", Err: err}
	}
	return c, c.Validate()
}

// LoadConfig reads and parses a configuration file.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, &Error{Code: CodeConfig, Msg: "read", Err: err}
	}
	return ParseConfig(data)
}

// Validate checks the configuration. Credentials must be ${env:NAME}
// references: a literal Authorization header or a literal value for an
// environment variable whose name looks secret is rejected.
func (c Config) Validate() error {
	if c.Schema != ConfigSchema {
		return errf(CodeConfig, "", "schema %q, want %q", c.Schema, ConfigSchema)
	}
	seen := map[string]bool{}
	for _, s := range c.Servers {
		if !serverName.MatchString(s.Name) {
			return errf(CodeConfig, s.Name, "name must match %s", serverName)
		}
		if seen[s.Name] {
			return errf(CodeConfig, s.Name, "duplicate server name")
		}
		seen[s.Name] = true
		switch s.Transport {
		case "stdio":
			if s.Command == "" || s.URL != "" || len(s.Headers) > 0 {
				return errf(CodeConfig, s.Name, "stdio needs command and no url/headers")
			}
		case "http":
			u, err := url.Parse(s.URL)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return errf(CodeConfig, s.Name, "http needs an absolute http(s) url")
			}
			if u.Scheme == "http" && !isLoopback(u.Hostname()) {
				return errf(CodeConfig, s.Name, "plain http is allowed only for loopback hosts")
			}
			if s.Command != "" || len(s.Env) > 0 {
				return errf(CodeConfig, s.Name, "http takes no command/env")
			}
		default:
			return errf(CodeConfig, s.Name, "transport %q is not supported (stdio, http)", s.Transport)
		}
		for k, v := range s.Headers {
			if isSecretName(k) && !envRef.MatchString(v) {
				return errf(CodeConfig, s.Name, "header %s must use a ${env:NAME} reference", k)
			}
		}
		for k, v := range s.Env {
			if isSecretName(k) && !envRef.MatchString(v) {
				return errf(CodeConfig, s.Name, "env %s must use a ${env:NAME} reference", k)
			}
		}
		if len(s.Tools.Allow) == 0 {
			return errf(CodeConfig, s.Name, "tools.allow is required (use [\"*\"] to expose every tool)")
		}
	}
	return nil
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func isSecretName(k string) bool {
	k = strings.ToLower(k)
	for _, w := range []string{"authorization", "token", "secret", "password", "key", "cookie", "credential"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// resolve expands ${env:NAME} references with lookup and returns the
// expanded value plus the secret values it introduced (for redaction).
func resolve(v string, lookup func(string) (string, bool)) (string, []string, error) {
	var secrets []string
	var missing string
	out := envRef.ReplaceAllStringFunc(v, func(m string) string {
		name := envRef.FindStringSubmatch(m)[1]
		val, ok := lookup(name)
		if !ok && missing == "" {
			missing = name
		}
		if val != "" {
			secrets = append(secrets, val)
		}
		return val
	})
	if missing != "" {
		return "", nil, fmt.Errorf("environment variable %s is not set", missing)
	}
	return out, secrets, nil
}

func (p ToolPolicy) allows(tool string) bool {
	return slices.Contains(p.Allow, "*") || slices.Contains(p.Allow, tool)
}

func (p ToolPolicy) sensitive(tool string) bool {
	return slices.Contains(p.Sensitive, "*") || slices.Contains(p.Sensitive, tool)
}
