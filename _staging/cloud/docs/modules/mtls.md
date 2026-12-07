# `mtls` — Internal Service Mesh Root CA & Mutual TLS

**Import path:** `github.com/krewire/services/cloud/mtls`  
**Source directory:** `cloud/mtls/`

## Purpose & PaaS Role

`mtls` provides an in-process ECDSA P-256 Certificate Authority and TLS 1.3 configuration helpers for mutual TLS (mTLS) between internal Cloud components.

> **Current wiring status:** Standalone library module; `server` is single-node and does not yet use an inter-node mTLS protocol.

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** 100% Go standard library (`crypto/ecdsa`, `crypto/elliptic`, `crypto/rand`, `crypto/tls`, `crypto/x509`, `encoding/pem`). Zero external dependencies.
- **Layering rules:** Scanned by `conformance/layering_test.go` as a leaf subsystem.

## Core Concepts & APIs (`mtls.go`)

- `CertificateAuthority`: Holds the self-signed ECDSA P-256 root CA certificate (10-year validity, `IsCA: true`, `KeyUsageCertSign | KeyUsageCRLSign`) and private key.
  - `NewCertificateAuthority(orgName string) (*CertificateAuthority, error)`: Generates a new root CA (defaults `orgName` to `"Krewire Cloud Internal Mesh CA"`).
  - `(*CertificateAuthority).CACertPEM() []byte`: Returns the PEM-encoded CA public certificate for distribution to peers.
  - `(*CertificateAuthority).IssueServerCertificate(commonName string, dnsNames []string, ips []net.IP) (tls.Certificate, error)`: Issues a 1-year `ExtKeyUsageServerAuth` leaf certificate signed by the CA.
  - `(*CertificateAuthority).IssueClientCertificate(commonName string) (tls.Certificate, error)`: Issues a 1-year `ExtKeyUsageClientAuth` leaf certificate signed by the CA.
- `ServerTLSConfig(caCertPEM []byte, serverCert tls.Certificate) (*tls.Config, error)`: Configures `ClientAuth: tls.RequireAndVerifyClientCert`, `ClientCAs` from `caCertPEM`, and `MinVersion: tls.VersionTLS13`.
- `ClientTLSConfig(caCertPEM []byte, clientCert tls.Certificate) (*tls.Config, error)`: Configures `Certificates`, `RootCAs` from `caCertPEM`, and `MinVersion: tls.VersionTLS13`.

## Realistic Usage Example

```go
package main

import (
	"log"
	"net"

	"github.com/krewire/services/cloud/mtls"
)

func main() {
	ca, err := mtls.NewCertificateAuthority("Krewire Mesh")
	if err != nil {
		log.Fatal(err)
	}

	srvCert, err := ca.IssueServerCertificate("controlplane.internal", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		log.Fatal(err)
	}
	cliCert, err := ca.IssueClientCertificate("worker-node-1")
	if err != nil {
		log.Fatal(err)
	}

	srvTLS, err := mtls.ServerTLSConfig(ca.CACertPEM(), srvCert)
	if err != nil {
		log.Fatal(err)
	}
	cliTLS, err := mtls.ClientTLSConfig(ca.CACertPEM(), cliCert)
	if err != nil {
		log.Fatal(err)
	}

	_, _ = srvTLS, cliTLS
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/mtls
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
