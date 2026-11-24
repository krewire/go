package supervisor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrEgressDenied is returned when a destination is not allow-listed, or an
// allow-listed host name resolves to a non-public address.
var ErrEgressDenied = errors.New("egress destination not allowed")

// EgressRule allows connections to one destination port on a host name, a
// wildcard domain (*.example.com, which does not match example.com itself),
// or an IP prefix.
type EgressRule struct {
	Host   string       // lower-case host name or "*.domain"; empty for Prefix rules
	Prefix netip.Prefix // valid for IP and CIDR rules
	Port   int
}

func (r EgressRule) String() string {
	if r.Prefix.IsValid() {
		if r.Prefix.IsSingleIP() {
			return net.JoinHostPort(r.Prefix.Addr().String(), strconv.Itoa(r.Port))
		}
		return r.Prefix.String() + ":" + strconv.Itoa(r.Port)
	}
	return r.Host + ":" + strconv.Itoa(r.Port)
}

// ParseEgressRules parses a comma-separated allow-list. Each entry needs an
// explicit port: "api.example.com:443", "*.example.com:443",
// "203.0.113.7:5432", "[2001:db8::1]:443" or "10.0.0.0/8:5432".
func ParseEgressRules(spec string) ([]EgressRule, error) {
	var rules []EgressRule
	for _, raw := range strings.Split(spec, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		r, err := parseEgressRule(raw)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", raw, err)
		}
		rules = append(rules, r)
	}
	return rules, nil
}

func parseEgressRule(raw string) (EgressRule, error) {
	i := strings.LastIndexByte(raw, ':')
	if i <= 0 || i == len(raw)-1 {
		return EgressRule{}, errors.New("want host:port")
	}
	hostPart, portPart := raw[:i], raw[i+1:]
	port, err := strconv.Atoi(portPart)
	if err != nil || port < 1 || port > 65535 {
		return EgressRule{}, errors.New("invalid port")
	}
	hostPart = strings.TrimSuffix(strings.TrimPrefix(hostPart, "["), "]")
	if strings.Contains(hostPart, "/") {
		p, err := netip.ParsePrefix(hostPart)
		if err != nil {
			return EgressRule{}, err
		}
		return EgressRule{Prefix: p.Masked(), Port: port}, nil
	}
	if a, err := netip.ParseAddr(hostPart); err == nil {
		return EgressRule{Prefix: netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), Port: port}, nil
	}
	host := strings.ToLower(strings.TrimSuffix(hostPart, "."))
	name := strings.TrimPrefix(host, "*.")
	if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" ||
		strings.HasPrefix(name, ".") || strings.Contains(name, "..") {
		return EgressRule{}, errors.New("invalid host name")
	}
	return EgressRule{Host: host, Port: port}, nil
}

// matchHost reports whether a host-name rule covers host.
func (r EgressRule) matchHost(host string) bool {
	if r.Host == "" {
		return false
	}
	if suffix, ok := strings.CutPrefix(r.Host, "*."); ok {
		return strings.HasSuffix(host, "."+suffix)
	}
	return host == r.Host
}

// publicAddr reports whether a is a globally routable unicast address. Host
// name rules only ever connect to such addresses, so an allow-listed name
// that resolves to loopback, a private range or a link-local address (for
// example through DNS rebinding) cannot reach the control plane or other
// workloads. Reaching a private address needs an explicit IP or CIDR rule.
func publicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	// Shared address space (RFC 6598) and the IPv4 benchmarking range.
	for _, p := range []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("198.18.0.0/15"),
	} {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// EgressProxy is an HTTP proxy that only connects to allow-listed
// destinations. It runs in the server; a sandbox reaches it through a Unix
// socket because the sandbox's network namespace has no other route out.
// It supports CONNECT (any TCP protocol, including HTTPS) and absolute-form
// plain HTTP requests.
type EgressProxy struct {
	Rules []EgressRule
	// Resolve looks up a host name; nil means net.DefaultResolver.
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	// Dial connects to a resolved address; nil means a net.Dialer.
	Dial func(ctx context.Context, addr netip.AddrPort) (net.Conn, error)
	// Logf receives one line per decision; nil discards them.
	Logf func(format string, args ...any)

	allowed atomic.Uint64
	denied  atomic.Uint64
	wg      sync.WaitGroup
}

// Counts returns how many connections were allowed and denied.
func (p *EgressProxy) Counts() (allowed, denied uint64) {
	return p.allowed.Load(), p.denied.Load()
}

// Authorize resolves host:port and returns the address to dial, or
// ErrEgressDenied.
func (p *EgressProxy) Authorize(ctx context.Context, host string, port int) (netip.AddrPort, error) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"), "."))
	if a, err := netip.ParseAddr(host); err == nil {
		a = a.Unmap()
		for _, r := range p.Rules {
			if r.Port == port && r.Prefix.IsValid() && r.Prefix.Contains(a) {
				return netip.AddrPortFrom(a, uint16(port)), nil
			}
		}
		return netip.AddrPort{}, fmt.Errorf("%w: %s", ErrEgressDenied, net.JoinHostPort(host, strconv.Itoa(port)))
	}
	matched := false
	for _, r := range p.Rules {
		if r.Port == port && r.matchHost(host) {
			matched = true
			break
		}
	}
	if !matched {
		return netip.AddrPort{}, fmt.Errorf("%w: %s:%d", ErrEgressDenied, host, port)
	}
	resolve := p.Resolve
	if resolve == nil {
		resolve = func(ctx context.Context, h string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", h)
		}
	}
	addrs, err := resolve(ctx, host)
	if err != nil {
		return netip.AddrPort{}, err
	}
	if len(addrs) == 0 {
		return netip.AddrPort{}, fmt.Errorf("%w: %s has no addresses", ErrEgressDenied, host)
	}
	// Every address must be public, not just the first: otherwise a later
	// dial fallback could land on a private one.
	for _, a := range addrs {
		if !publicAddr(a) {
			return netip.AddrPort{}, fmt.Errorf("%w: %s resolves to non-public address %s", ErrEgressDenied, host, a)
		}
	}
	return netip.AddrPortFrom(addrs[0].Unmap(), uint16(port)), nil
}

func (p *EgressProxy) logf(format string, args ...any) {
	if p.Logf != nil {
		p.Logf(format, args...)
	}
}

// Serve accepts proxy connections on ln until it is closed.
func (p *EgressProxy) Serve(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.handle(c)
		}()
	}
}

func (p *EgressProxy) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})

	var host string
	var port int
	if req.Method == http.MethodConnect {
		h, ps, err := net.SplitHostPort(req.Host)
		if err != nil {
			writeProxyStatus(c, http.StatusBadRequest)
			return
		}
		host = h
		port, _ = strconv.Atoi(ps)
	} else {
		if req.URL == nil || req.URL.Scheme != "http" || req.URL.Host == "" {
			writeProxyStatus(c, http.StatusBadRequest)
			return
		}
		host = req.URL.Hostname()
		port = 80
		if ps := req.URL.Port(); ps != "" {
			port, _ = strconv.Atoi(ps)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	addr, err := p.Authorize(ctx, host, port)
	if err != nil {
		p.denied.Add(1)
		p.logf("egress denied: %v", err)
		writeProxyStatus(c, http.StatusForbidden)
		return
	}
	dial := p.Dial
	if dial == nil {
		dial = func(ctx context.Context, a netip.AddrPort) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", a.String())
		}
	}
	up, err := dial(ctx, addr)
	if err != nil {
		p.logf("egress dial %s:%d failed: %v", host, port, err)
		writeProxyStatus(c, http.StatusBadGateway)
		return
	}
	defer up.Close()
	p.allowed.Add(1)
	p.logf("egress allowed: %s:%d via %s", host, port, addr)

	if req.Method == http.MethodConnect {
		if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
			return
		}
	} else {
		// One request per connection: the upstream connection was
		// authorized for this request's destination only.
		req.Close = true
		req.Header.Del("Proxy-Authorization")
		req.Header.Del("Proxy-Connection")
		if err := req.Write(up); err != nil {
			return
		}
	}
	// Bytes the client already sent after the request head (pipelined
	// data or an early TLS ClientHello) are in br.
	pipe(c, br, up)
}

func writeProxyStatus(c net.Conn, status int) {
	_, _ = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", status, http.StatusText(status))
}

// pipe copies a<->b until either side finishes. src is a's reader, which may
// hold buffered bytes.
func pipe(a net.Conn, src io.Reader, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(b, src)
		closeWrite(b)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(a, b)
		closeWrite(a)
		done <- struct{}{}
	}()
	<-done
	<-done
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.Close()
}
