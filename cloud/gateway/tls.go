package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"golang.org/x/crypto/acme/autocert"
)

// DomainValidator verifies whether a hostname is authorized to receive an SSL/TLS certificate.
type DomainValidator interface {
	IsDomainAllowed(ctx context.Context, host string) bool
}

// TLSConfigOptions holds configuration for ACME TLS certificate automation.
type TLSConfigOptions struct {
	BaseDomain      string
	CertDir         string
	DomainValidator DomainValidator
	Email           string
}

// TLSManager manages ACME Let's Encrypt TLS issuance, disk caching, and HTTP redirecting.
type TLSManager struct {
	baseDomain string
	certDir    string
	manager    *autocert.Manager
	validator  DomainValidator
}

// NewTLSManager creates an autocert-backed TLS manager.
func NewTLSManager(opts TLSConfigOptions) *TLSManager {
	baseDomain := strings.ToLower(strings.TrimPrefix(opts.BaseDomain, "."))
	if baseDomain == "" {
		baseDomain = "krewire.dev"
	}

	certDir := opts.CertDir
	if certDir == "" {
		certDir = os.Getenv("CLOUD_CERT_DIR")
		if certDir == "" {
			certDir = "/var/lib/krewire/certs"
		}
	}

	// Ensure directory exists if permitted
	_ = os.MkdirAll(certDir, 0700)

	tm := &TLSManager{
		baseDomain: baseDomain,
		certDir:    certDir,
		validator:  opts.DomainValidator,
	}

	manager := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(certDir),
		HostPolicy: tm.HostPolicy,
		Email:      opts.Email,
	}
	tm.manager = manager
	return tm
}

// HostPolicy validates whether TLS certificate issuance is authorized for the given host.
func (tm *TLSManager) HostPolicy(ctx context.Context, host string) error {
	cleanHost, err := cleanAndValidateHost(host)
	if err != nil {
		return fmt.Errorf("host %q is invalid: %w", host, err)
	}

	// 1. Allow root base domain (e.g. "krewire.dev")
	if cleanHost == tm.baseDomain {
		return nil
	}

	// 2. Allow subdomains of base domain (e.g. "my-app.krewire.dev")
	if strings.HasSuffix(cleanHost, "."+tm.baseDomain) {
		return nil
	}

	// 3. Check custom domain validation callback if configured
	if tm.validator != nil && tm.validator.IsDomainAllowed(ctx, cleanHost) {
		return nil
	}

	return fmt.Errorf("host %q is not authorized for automatic TLS certificate issuance", host)
}

// TLSConfig returns the standard *tls.Config configured with SNI GetCertificate.
func (tm *TLSManager) TLSConfig() *tls.Config {
	return tm.manager.TLSConfig()
}

// AutocertManager returns the underlying autocert.Manager instance.
func (tm *TLSManager) AutocertManager() *autocert.Manager {
	return tm.manager
}

// HTTPRedirectHandler handles HTTP-01 ACME challenges and redirects all other traffic to HTTPS.
// It strictly validates the Host header before constructing absolute redirects to prevent
// Host-header injection, open redirects, and cache poisoning.
//
// If the Host header cannot be validated or is unregistered, the canonical BaseDomain is used
// as the redirect target. Malformed hosts or suspicious characters trigger an HTTP 400 Bad Request.
func (tm *TLSManager) HTTPRedirectHandler() http.Handler {
	acmeHandler := tm.manager.HTTPHandler(nil)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Pass ACME challenges through to autocert handler without host dependency
		if strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
			acmeHandler.ServeHTTP(w, r)
			return
		}

		ctx := r.Context()
		rawHost := r.Host
		if rawHost == "" {
			rawHost = r.URL.Host
		}

		cleanHost, err := cleanAndValidateHost(rawHost)
		if err != nil {
			http.Error(w, "Bad Request: invalid host authority", http.StatusBadRequest)
			return
		}

		// Ensure redirect destination is safe-by-construction.
		// If host is authorized by HostPolicy (base domain, tenant subdomain, or registered custom domain),
		// preserve it. Otherwise, fallback strictly to canonical baseDomain.
		redirectHost := cleanHost
		if err := tm.HostPolicy(ctx, cleanHost); err != nil {
			redirectHost = tm.baseDomain
		}

		target := "https://" + redirectHost + r.URL.RequestURI()
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
	})
}

// cleanAndValidateHost parses and validates a raw host string (which may include a port).
// It rejects userinfo, control characters, trailing dots, IP literals, and invalid label syntax.
func cleanAndValidateHost(rawHost string) (string, error) {
	if rawHost == "" {
		return "", errors.New("empty host")
	}

	// Reject whitespace, control characters, userinfo (@), and path separators
	for i := 0; i < len(rawHost); i++ {
		b := rawHost[i]
		if b <= 0x20 || b == 0x7f || b == '@' || b == '/' || b == '\\' {
			return "", errors.New("invalid character in host")
		}
	}

	host := rawHost
	if strings.Contains(rawHost, ":") {
		h, port, err := net.SplitHostPort(rawHost)
		if err != nil {
			return "", fmt.Errorf("malformed host:port: %w", err)
		}
		if port == "" {
			return "", errors.New("empty port in host authority")
		}
		for i := 0; i < len(port); i++ {
			if port[i] < '0' || port[i] > '9' {
				return "", errors.New("non-numeric port in host authority")
			}
		}
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return "", errors.New("port out of range in host authority")
		}
		host = h
	}

	// Reject trailing dot
	if strings.HasSuffix(host, ".") {
		return "", errors.New("trailing dot in host is not permitted")
	}

	// Reject raw IP literals (e.g. 127.0.0.1, [::1]) unless specifically needed
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return "", errors.New("ip literal host is not permitted")
	}

	host = strings.ToLower(host)
	if !isValidDomain(host) {
		return "", errors.New("invalid domain label syntax")
	}

	return host, nil
}

// isValidDomain validates RFC 1123 DNS hostname syntax.
func isValidDomain(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			b := label[i]
			if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-') {
				return false
			}
		}
	}
	return true
}
