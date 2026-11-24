package gateway

import (
	"net"
	"net/http"
	"time"
)

// Upstream transport defaults. The standard library default of two idle
// connections per host is far too small for a shared edge proxy that fans out
// to many internal workload ports, so the gateway owns an explicit pool.
const (
	DefaultMaxIdleConns           = 500
	DefaultMaxIdleConnsPerHost    = 100
	DefaultIdleConnTimeout        = 90 * time.Second
	DefaultResponseHeaderTimeout  = 30 * time.Second
	defaultUpstreamDialTimeout    = 5 * time.Second
	defaultUpstreamKeepAlive      = 30 * time.Second
	defaultUpstreamTLSHandshake   = 10 * time.Second
	defaultUpstreamExpectContinue = 1 * time.Second
)

// NewUpstreamTransport builds the pooled HTTP transport used by the reverse
// proxy. A non-positive responseHeaderTimeout falls back to
// DefaultResponseHeaderTimeout; the timeout bounds how long a stuck backend can
// block a gateway goroutine before the proxy answers 502.
func NewUpstreamTransport(responseHeaderTimeout time.Duration) *http.Transport {
	if responseHeaderTimeout <= 0 {
		responseHeaderTimeout = DefaultResponseHeaderTimeout
	}

	return &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   defaultUpstreamDialTimeout,
			KeepAlive: defaultUpstreamKeepAlive,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          DefaultMaxIdleConns,
		MaxIdleConnsPerHost:   DefaultMaxIdleConnsPerHost,
		IdleConnTimeout:       DefaultIdleConnTimeout,
		TLSHandshakeTimeout:   defaultUpstreamTLSHandshake,
		ExpectContinueTimeout: defaultUpstreamExpectContinue,
		ResponseHeaderTimeout: responseHeaderTimeout,
	}
}
