# `infra`

Import root: `pkg.krewire.com/go/infra`

## Purpose

Declarative infrastructure contracts, planning/approval/apply engine, state storage, drift inspection, and deployment target helpers.

## Subpackages

- `pkg.krewire.com/go/infra/contract`: Provider capability, resource, and secret resolver interfaces.
- `pkg.krewire.com/go/infra/engine`: Canonical plan/approve/apply engine and verification evidence mapping.
- `pkg.krewire.com/go/infra/store`: State persistence backends.
- `pkg.krewire.com/go/infra/providers/localfile`: Local filesystem provider implementation.
- `pkg.krewire.com/go/infra/conformance`: Reusable lifecycle conformance suite for provider implementations.
- `pkg.krewire.com/go/infra/deploy`: Deployment target definitions and registries.

## Verification

```bash
cd go/infra
gofmt -l .
go vet ./...
go test -cover ./...
CGO_ENABLED=0 go build ./...
```
