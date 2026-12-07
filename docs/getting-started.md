# Getting Started with Krewire Cloud

This guide explains how to set up, build, and run **Krewire Cloud** in a local development environment.

## Prerequisites

- **Go**: Version 1.27.1 or newer.
- **Git**: Configured for your GitHub account.
- **SQLite**: Pure Go SQLite is used for zero-config persistence.
- **Docker** (optional): For building the server image. Workloads always run as host processes, never in containers.

## Local Setup

1. **Clone the repository** (or use the monorepo workspace):
   ```bash
   git clone https://github.com/krewire/services/cloud.git
   cd cloud
   ```

2. **Synchronize Go workspace**:
   If working from the Krewire workspace root:
   ```bash
   go work sync
   ```

3. **Build the server binary**:
   ```bash
   go build -o bin/krewire-cloud-server ./cmd/krewire-cloud-server
   ```

## Configuration & Environment Variables

Krewire Cloud is configured through environment variables:

- `PORT`: plain-HTTP port for the API, console, and gateway (default: `8443`).
- `CLOUD_DOMAIN`: base domain for workload hostnames (default: `krewire.dev`; the Dockerfile sets `cloud.krewire.com`).
- `CLOUD_DB_PATH`: SQLite database file path (default: `./cloud.db`, or `:memory:` for ephemeral runs).
- `CLOUD_CERT_DIR`: ACME certificate cache directory for the gateway TLS manager (default: `/var/lib/krewire/certs`; the TLS manager is not attached to the listener yet).
- `AUTH_URL`: Krewire Auth server used for delegated console login (default: `https://auth.krewire.com`).
- `CLOUD_DEV_AUTH`: `true` enables local login and an implicit developer session for API calls without an `Authorization` header. Development only.
- `CLOUD_WEBHOOK_SECRET`: fallback HMAC secret for the Git push webhook.
- `CLOUD_LANDING_DIR`: directory of the static landing page served at `/`.
- `CLOUD_DRAIN_TIMEOUT`: how long shutdown waits for workloads to drain (default: `10s`).
- `CLOUD_RESTORE_ON_START`: restore the workloads and routes that were running before the last stop (default: `true`; needs the SQLite store).

Deployments run `go build` on the server for the host platform (override with `CLOUD_BUILD_GOOS`/`CLOUD_BUILD_GOARCH`). For runtime prerequisites, see [platform-capability.md](platform-capability.md#10-reliability-security-and-operational-prerequisites).

## Running the Cloud Server Locally

Start the server in development mode:

```bash
PORT=8443 CLOUD_DEV_AUTH=true CLOUD_DB_PATH=":memory:" go run ./cmd/krewire-cloud-server
```

Verify that the health check responds:

```bash
curl -s http://127.0.0.1:8443/healthz
# Response: {"status":"healthy","time":"..."}
```

## Running with Docker Compose & PostgreSQL (`krewire-db`)

Cloud provides a complete containerized stack in `docker-compose.yml`:

```bash
# Start the dedicated PostgreSQL 17 database service
docker compose up -d krewire-db

# Or start the full stack (cloud-server, krewire-db, landing)
docker compose up -d
```

The `krewire-db` service exposes PostgreSQL on port 5432 with persistence mounted to `krewire-db-data`. Credentials and database names are loaded from `.env`.

## Running via Docker

Build and run the production Alpine-based container from the workspace root (the directory that contains `cloud/`, `auth/`, `krewire/`, and so on):

```bash
docker build -t krewire-cloud -f cloud/Dockerfile .
docker run -p 8443:8443 -v cloud_data:/data krewire-cloud
```

The Dockerfile has to be built from a workspace root that contains `go.work` and the sibling module directories. Its runtime image does not include `go` or `git`, so deployments cannot build inside it as written.
