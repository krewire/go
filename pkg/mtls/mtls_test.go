package mtls

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMTLS_EndToEndAuthentication(t *testing.T) {
	// 1. Initialize Root CA
	ca, err := NewCertificateAuthority("Test Cloud Mesh CA")
	if err != nil {
		t.Fatalf("failed to create CA: %v", err)
	}

	// 2. Issue Server certificate for 127.0.0.1
	serverCert, err := ca.IssueServerCertificate("cloud-server.internal", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("failed to issue server cert: %v", err)
	}

	// 3. Issue Client certificate for krew worker daemon
	clientCert, err := ca.IssueClientCertificate("krew-worker-01")
	if err != nil {
		t.Fatalf("failed to issue client cert: %v", err)
	}

	serverTLSConfig, err := ServerTLSConfig(ca.CACertPEM(), serverCert)
	if err != nil {
		t.Fatalf("failed to build server TLS config: %v", err)
	}

	clientTLSConfig, err := ClientTLSConfig(ca.CACertPEM(), clientCert)
	if err != nil {
		t.Fatalf("failed to build client TLS config: %v", err)
	}

	// 4. Start HTTPS server with mTLS client auth requirement
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "missing peer cert", http.StatusUnauthorized)
			return
		}
		clientCN := r.TLS.PeerCertificates[0].Subject.CommonName
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("authenticated: " + clientCN))
	}))
	ts.TLS = serverTLSConfig
	ts.StartTLS()
	defer ts.Close()

	// 5. Client with valid mTLS certificate connects successfully
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: clientTLSConfig,
		},
	}

	resp, err := client.Get(ts.URL)
	if err != nil {
		t.Fatalf("mTLS request failed: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "authenticated: krew-worker-01" {
		t.Fatalf("expected authenticated: krew-worker-01, got %d %s", resp.StatusCode, string(body))
	}

	// 6. Client without client certificate -> Handshake rejected
	insecureClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
			},
		},
	}
	_, errWithoutCert := insecureClient.Get(ts.URL)
	if errWithoutCert == nil {
		t.Fatalf("expected mTLS handshake error without client cert, got success")
	}
}
