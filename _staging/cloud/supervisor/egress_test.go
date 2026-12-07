package supervisor

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseEgressRules(t *testing.T) {
	rules, err := ParseEgressRules(" api.example.com:443, *.svc.example.org:8443,203.0.113.7:5432,[2001:db8::1]:443, 10.1.0.0/16:6379 ")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"api.example.com:443", "*.svc.example.org:8443", "203.0.113.7:5432", "[2001:db8::1]:443", "10.1.0.0/16:6379"}
	if len(rules) != len(want) {
		t.Fatalf("got %d rules, want %d", len(rules), len(want))
	}
	for i, r := range rules {
		if r.String() != want[i] {
			t.Errorf("rule %d = %q, want %q", i, r.String(), want[i])
		}
	}
	for _, bad := range []string{"example.com", "example.com:0", "example.com:99999", ":443", "exa mple.com:443", "*.:443", "a/b:1", "10.0.0.0/33:1"} {
		if _, err := ParseEgressRules(bad); err == nil {
			t.Errorf("ParseEgressRules(%q) succeeded", bad)
		}
	}
	if r, err := ParseEgressRules(""); err != nil || r != nil {
		t.Fatalf("empty spec = %v, %v", r, err)
	}
}

func fakeResolver(m map[string][]string) func(context.Context, string) ([]netip.Addr, error) {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, s := range m[host] {
			out = append(out, netip.MustParseAddr(s))
		}
		return out, nil
	}
}

func TestEgressAuthorize(t *testing.T) {
	rules, _ := ParseEgressRules("api.example.com:443,*.cdn.example.net:443,rebind.example.com:443,10.0.0.0/8:5432")
	p := &EgressProxy{Rules: rules, Resolve: fakeResolver(map[string][]string{
		"api.example.com":     {"93.184.216.34"},
		"img.cdn.example.net": {"93.184.216.35", "2606:2800:220:1::1"},
		"rebind.example.com":  {"93.184.216.36", "127.0.0.1"},
	})}
	ctx := context.Background()
	allowed := []struct {
		host string
		port int
	}{
		{"api.example.com", 443}, {"API.Example.com.", 443}, {"img.cdn.example.net", 443}, {"10.2.3.4", 5432},
	}
	for _, c := range allowed {
		if _, err := p.Authorize(ctx, c.host, c.port); err != nil {
			t.Errorf("Authorize(%s:%d) = %v, want allowed", c.host, c.port, err)
		}
	}
	denied := []struct {
		host string
		port int
	}{
		{"api.example.com", 80},       // wrong port
		{"evil.com", 443},             // not listed
		{"cdn.example.net", 443},      // wildcard does not match the apex
		{"rebind.example.com", 443},   // one address is loopback
		{"127.0.0.1", 8443},           // control plane on loopback
		{"10.2.3.4", 22},              // listed prefix, other port
		{"169.254.169.254", 80},       // cloud metadata endpoint
		{"[::1]", 443},                // IPv6 loopback
		{"192.168.1.10", 5432},        // private, not in listed prefix
		{"api.example.com.evil", 443}, // suffix trick
	}
	for _, c := range denied {
		if _, err := p.Authorize(ctx, c.host, c.port); !errors.Is(err, ErrEgressDenied) {
			t.Errorf("Authorize(%s:%d) = %v, want ErrEgressDenied", c.host, c.port, err)
		}
	}
}

// TestEgressProxyConnect runs the proxy end to end: an allowed CONNECT is
// tunnelled to the upstream, a denied one gets 403 and never dials.
func TestEgressProxyConnect(t *testing.T) {
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	go func() {
		for {
			c, err := upstream.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	upAddr := netip.MustParseAddrPort(upstream.Addr().String())

	rules, _ := ParseEgressRules("echo.example.com:7")
	var dials atomic.Int32
	p := &EgressProxy{
		Rules:   rules,
		Resolve: fakeResolver(map[string][]string{"echo.example.com": {"93.184.216.34"}}),
		Dial: func(ctx context.Context, a netip.AddrPort) (net.Conn, error) {
			dials.Add(1)
			var d net.Dialer
			return d.DialContext(ctx, "tcp", upAddr.String())
		},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { _ = p.Serve(ln) }()

	connect := func(target string) (*http.Response, net.Conn, *bufio.Reader) {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
		br := bufio.NewReader(c)
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		return resp, c, br
	}

	resp, c, br := connect("echo.example.com:7")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("allowed CONNECT status = %d", resp.StatusCode)
	}
	_, _ = io.WriteString(c, "ping\n")
	line, _ := br.ReadString('\n')
	if strings.TrimSpace(line) != "ping" {
		t.Fatalf("tunnel echo = %q", line)
	}
	c.Close()

	resp, c, _ = connect(upAddr.String())
	c.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("denied CONNECT status = %d, want 403", resp.StatusCode)
	}
	if dials.Load() != 1 {
		t.Fatalf("dials = %d, want 1 (denied request must not dial)", dials.Load())
	}
	if a, d := p.Counts(); a != 1 || d != 1 {
		t.Fatalf("counts = %d allowed, %d denied", a, d)
	}
}
