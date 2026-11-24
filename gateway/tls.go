package gateway

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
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
	host = strings.ToLower(host)
	if idx := strings.IndexByte(host, ':'); idx != -1 {
		host = host[:idx]
	}

	// 1. Allow root base domain (e.g. "krewire.dev")
	if host == tm.baseDomain {
		return nil
	}

	// 2. Allow subdomains of base domain (e.g. "my-app.krewire.dev")
	if strings.HasSuffix(host, "."+tm.baseDomain) {
		return nil
	}

	// 3. Check custom domain validation callback if configured
	if tm.validator != nil && tm.validator.IsDomainAllowed(ctx, host) {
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
func (tm *TLSManager) HTTPRedirectHandler() http.Handler {
	acmeHandler := tm.manager.HTTPHandler(nil)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Pass ACME challenges through to autocert handler
		if strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
			acmeHandler.ServeHTTP(w, r)
			return
		}

		// Clean host header
		host := r.Host
		if idx := strings.IndexByte(host, ':'); idx != -1 {
			host = host[:idx]
		}

		target := "https://" + host + r.URL.RequestURI()
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
	})
}
