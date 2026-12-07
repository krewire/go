# `server` — `krewire-cloud-server` Daemon Entrypoint & Lifecycle

**Import path:** `github.com/krewire/services/cloud/server`  
**Source directory:** `cloud/server/`

## Purpose & PaaS Role

`server` is the executable entrypoint (`package main`) that wires all Krewire Cloud subsystems into a single static binary. It loads configuration from environment variables and CLI flags, validates workload isolation policies (running the Linux namespace sandbox preflight when `CLOUD_ISOLATION_MODE=strict_enforced`), initializes persistence (`SQLiteStore` or `MemoryStore`), mounts the API and edge gateway handlers, restores previously running workloads on startup, and orchestrates graceful HTTP shutdown and process draining on `SIGINT`/`SIGTERM`.

## Architectural Position

- **Layer:** Layer 4 (PaaS binary entrypoint).
- **Internal Cloud dependencies (`go.mod`):** `api`, `billing`, `controlplane`, `gateway`, `runner`, `supervisor`, `version`.
- **Ecosystem dependencies:** `github.com/krewire/services/auth/{audit,identity,rbac}`, `github.com/krewire/krewire/{auth,router}`.
- **Conformance:** `conformance/platform_test.go` verifies `CGO_ENABLED=0` builds and cross-compilation of `./server` for `linux/amd64`, `darwin/arm64`, and `windows/amd64`.

## Core Concepts & APIs

### Configuration (`config.go`)

- Defaults: `DefaultServerPort = "8443"`, `DefaultBaseDomain = "krewire.dev"`, `DefaultSupervisorStartPort = 20000`.
- `Config` & `LoadConfig() (*Config, error)` read:
  - `PORT` (default `8443`), `CLOUD_DOMAIN` (default `krewire.dev`), `AUTH_URL` (default `https://auth.krewire.com`).
  - `CLOUD_DB_PATH` (`:memory:` or SQLite file path; falls back to in-memory if empty or open fails).
  - `CLOUD_CERT_DIR`, `CLOUD_LANDING_DIR` (auto-probes common `landing/.krewire/build` paths), `CLOUD_SOURCE_ROOT`.
  - `CLOUD_DEV_AUTH=true` or `--dev-auth` / `-dev-auth`.
  - `CLOUD_GATEWAY_STRIP_COOKIES` (comma-separated) and `CLOUD_GATEWAY_STRIP_AUTHORIZATION=true`.
  - `CLOUD_BUILD_GOOS`, `CLOUD_BUILD_GOARCH`.
  - `CLOUD_RESTORE_ON_START` (default `true`), `CLOUD_DRAIN_TIMEOUT` (default `10s`).

### Application Lifecycle (`app.go`, `main.go`)

- `NewApp(cfg *Config) (*App, error)`:
  - Opens `SQLiteStore` (when `DBPath` is a file path) or `MemoryStore`.
  - Reads `supervisor.IsolationFromEnv(os.Getenv)` and rejects `permissive_dev` unless `cfg.DevAuth` is true (`checkIsolationPolicy`).
  - Calls `sup.SetIsolation(isolation)` (running the sandbox preflight in `strict_enforced` mode) and logs `describeIsolation(isolation)`.
  - Instantiates `runner.Builder`, `gateway.Router`, `billing.Meter`, `kauth.Client`, in-memory `identity` stores, `audit.MemoryLedger`, `rbac.Evaluator`, and `api.Server`.
  - Builds `rootMux` dispatching `/login`, `/register`, `/logout`, `/2fa`, `/console`, `/auth/`, `/api/`, `/healthz`, and requests to `localhost`/`127.0.0.1`/`BaseDomain` to `api.Server.Handler()`, and all other hosts (`<slug>.<CLOUD_DOMAIN>`) to `gateway.Router`.
- `(*App).Run(ctx context.Context) error`:
  - Starts `http.Server` with `ReadHeaderTimeout: 5s`, `ReadTimeout: 30s`, `WriteTimeout: 60s`, `IdleTimeout: 120s`, `MaxHeaderBytes: 1 << 20`.
  - Runs `apiServer.RestoreWorkloads` asynchronously when `persistent && RestoreOnStart`.
  - On `SIGINT`/`SIGTERM`, cancels restore, waits for restore completion, calls `server.Shutdown` (10s timeout), calls `supervisor.DrainAll(cfg.DrainTimeout)`, and closes `router` and `store`.

## Realistic Usage Example

Run locally in development mode with SQLite persistence and source deploys enabled:

```bash
cd /home/krewire/workspace/krewire/cloud
CLOUD_DEV_AUTH=true \
CLOUD_DB_PATH=./cloud.db \
CLOUD_SOURCE_ROOT=/tmp/krewire-sources \
PORT=8443 \
go run ./server
```

Build a static, CGO-free production binary:

```bash
cd /home/krewire/workspace/krewire/cloud/server
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o krewire-cloud-server .
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/server
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
