# `compliance` — Data Residency, PII Encryption & PDP Audit Helpers

**Import path:** `github.com/krewire/services/cloud/compliance`  
**Source directory:** `cloud/compliance/`

## Purpose & PaaS Role

`compliance` provides regulatory compliance primitives aligned with Indonesian personal data protection law (**UU PDP No. 27/2022** and **PP 71/2019**). It offers data-residency validation, authenticated AES-256-GCM encryption for personally identifiable information (PII), and structured data-subject access audit logging.

> **Current wiring status:** Standalone library module; not yet invoked directly by `server` request handlers.

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** Go standard library (`crypto/aes`, `crypto/cipher`, `crypto/rand`, `encoding/base64`) plus `github.com/krewire/services/auth/audit` for the `audit.Ledger` interface.
- **Layering rules:** Leaf subsystem; scanned by `conformance/layering_test.go`.

## Core Concepts & APIs (`compliance.go`)

### Indonesian Data Residency Enforcement

- `AllowedIndonesianRegions`: Map of accepted region identifiers (`"id"`, `"id-jkt"`, `"jakarta"`, `"indonesia"`, `"ap-southeast-3"`, `"asia-southeast2"`).
- `EnforceDataResidency(region string) error`: Normalizes `region` (trimmed, lowercased) and returns `ErrDataResidencyViolation` if it is not in `AllowedIndonesianRegions`.

### Authenticated PII Encryption

- `EncryptPII(plaintext string, key32Bytes []byte) (string, error)`: Encrypts `plaintext` with AES-256-GCM using a random nonce from `crypto/rand`, prepends the nonce to the ciphertext, and returns a standard base64 string. Requires a 32-byte key.
- `DecryptPII(ciphertextB64 string, key32Bytes []byte) (string, error)`: Base64-decodes and authenticates/decrypts the payload, returning `ErrInvalidCiphertext` if the ciphertext is truncated or tampered with.

### Data-Subject Access Auditing

- `AuditDataSubjectAccess(ctx context.Context, ledger audit.Ledger, actorID, dataSubjectID, purpose string, allowed bool) error`: Records an `audit.Event` with `Action: "pdp.data_access"`, `Resource: "personal_data"`, `TargetID: dataSubjectID`, `Status: "success"` or `"denied"`, and metadata tagging `"regulation": "UU PDP No. 27/2022"`. Safely no-ops if `ledger == nil`.

### Sentinel Errors

- `ErrDataResidencyViolation`
- `ErrInvalidCiphertext`

## Realistic Usage Example

```go
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/cloud/compliance"
)

func main() {
	if err := compliance.EnforceDataResidency("id-jkt"); err != nil {
		log.Fatal(err)
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		log.Fatal(err)
	}

	sealed, err := compliance.EncryptPII("nik:3171000000000001", key)
	if err != nil {
		log.Fatal(err)
	}
	plain, err := compliance.DecryptPII(sealed, key)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Decrypted:", plain)

	ledger := audit.NewMemoryLedger()
	_ = compliance.AuditDataSubjectAccess(context.Background(), ledger, "user_admin", "subj_42", "billing_invoice", true)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/compliance
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
