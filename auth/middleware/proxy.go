package middleware

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
)

type proxyContextKey struct{}

// ProxyConfig holds the configured trusted proxy networks and evaluation rules.
type ProxyConfig struct {
	TrustedNetworks []*net.IPNet
}

// IsTrusted reports whether ip belongs to any configured trusted proxy network.
func (p *ProxyConfig) IsTrusted(ip net.IP) bool {
	if p == nil || ip == nil {
		return false
	}
	for _, network := range p.TrustedNetworks {
		if network != nil && network.Contains(ip) {
			return true
		}
	}
	return false
}

// ParseCIDRs parses a list of CIDR strings or bare IP addresses into []*net.IPNet.
// A bare IP (IPv4 or IPv6) is converted into a host-specific CIDR (/32 or /128).
func ParseCIDRs(cidrs ...string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, entry := range cidrs {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			_, ipNet, err := net.ParseCIDR(entry)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", entry, err)
			}
			out = append(out, ipNet)
		} else {
			ip := net.ParseIP(entry)
			if ip == nil {
				return nil, fmt.Errorf("invalid IP address %q", entry)
			}
			if ip4 := ip.To4(); ip4 != nil {
				out = append(out, &net.IPNet{IP: ip4, Mask: net.CIDRMask(32, 32)})
			} else {
				out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(128, 128)})
			}
		}
	}
	return out, nil
}

// DefaultPrivateNetworks returns standard loopback and private networks:
// - 127.0.0.0/8 (IPv4 loopback)
// - 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 (RFC 1918)
// - 169.254.0.0/16 (IPv4 link-local)
// - ::1/128 (IPv6 loopback)
// - fc00::/7 (IPv6 ULA)
// - fe80::/10 (IPv6 link-local)
func DefaultPrivateNetworks() []*net.IPNet {
	cidrs := []string{
		"127.0.0.0/8",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"169.254.0.0/16",
		"::1/128",
		"fc00::/7",
		"fe80::/10",
	}
	nets, _ := ParseCIDRs(cidrs...)
	return nets
}

// TrustProxy returns middleware that decides whether the chain in front of
// the server is trusted to rewrite client identity headers.
// When trusted is true, it defaults to standard private and loopback networks.
// When trusted is false, no proxies are trusted.
func TrustProxy(trusted bool) func(http.Handler) http.Handler {
	if !trusted {
		return TrustProxyNetworks()
	}
	return TrustProxyNetworks(DefaultPrivateNetworks()...)
}

// TrustProxyNetworks returns middleware that trusts only the specified IP networks.
func TrustProxyNetworks(networks ...*net.IPNet) func(http.Handler) http.Handler {
	cfg := &ProxyConfig{TrustedNetworks: networks}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), proxyContextKey{}, cfg)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// parsePeerIP extracts and parses the IP address from r.RemoteAddr.
func parsePeerIP(remoteAddr string) net.IP {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	return net.ParseIP(host)
}

// ClientIP resolves the connecting client's IP address.
// When the immediate peer (RemoteAddr) belongs to a configured trusted proxy network,
// it parses the X-Forwarded-For chain from right to left using a trusted-hop algorithm,
// stopping at the first untrusted IP. If X-Forwarded-For is absent or invalid,
// X-Real-IP is checked. If the immediate peer is untrusted, all forwarding
// headers are ignored and the transport peer address is returned.
func ClientIP(r *http.Request) string {
	peerIP := parsePeerIP(r.RemoteAddr)
	if peerIP == nil {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && host != "" {
			return host
		}
		return r.RemoteAddr
	}

	cfg, _ := r.Context().Value(proxyContextKey{}).(*ProxyConfig)
	if cfg == nil || !cfg.IsTrusted(peerIP) {
		return peerIP.String()
	}

	// Immediate peer is trusted. Inspect X-Forwarded-For chain.
	if xffValues := r.Header.Values("X-Forwarded-For"); len(xffValues) > 0 {
		var candidates []net.IP
		valid := true
		for _, headerVal := range xffValues {
			for _, part := range strings.Split(headerVal, ",") {
				token := strings.TrimSpace(part)
				if token == "" {
					continue
				}
				// Any token with unexpected port or invalid IP syntax marks the chain as invalid.
				ip := net.ParseIP(token)
				if ip == nil {
					valid = false
					break
				}
				candidates = append(candidates, ip)
			}
			if !valid {
				break
			}
		}

		if valid && len(candidates) > 0 {
			// Walk backwards from rightmost entry (closest to immediate trusted peer)
			for i := len(candidates) - 1; i >= 0; i-- {
				if !cfg.IsTrusted(candidates[i]) {
					return candidates[i].String()
				}
			}
			// All candidates in the chain are trusted proxies; return the leftmost
			return candidates[0].String()
		}
	}

	// Fallback to X-Real-IP if present and valid
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if ip := net.ParseIP(xri); ip != nil {
			return ip.String()
		}
	}

	return peerIP.String()
}

// IsSecure reports whether the original request reached the server over HTTPS,
// either through in-process TLS termination or through a trusted proxy's
// X-Forwarded-Proto header.
func IsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	peerIP := parsePeerIP(r.RemoteAddr)
	if peerIP == nil {
		return false
	}
	cfg, _ := r.Context().Value(proxyContextKey{}).(*ProxyConfig)
	if cfg == nil || !cfg.IsTrusted(peerIP) {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}
