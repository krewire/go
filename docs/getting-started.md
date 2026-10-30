# Getting Started with Krewire Cloud

This guide explains how to set up, build, and run **Krewire Cloud** in a local development environment.

## Prerequisites

- **Go**: Version 1.27.1 or newer.
- **Git**: Configured for your GitHub account.
- **SQLite**: Pure Go SQLite is used for zero-config persistence.
- **Docker** (optional): For testing containerized runner execution and staging deployments.

## Local Setup

1. **Clone the repository** (or use the monorepo workspace):
   ```bash
   git clone https://github.com/krewire/cloud.git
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

- `PORT`: HTTP API port (default: `8443`).
- `CLOUD_DOMAIN`: Base domain for workload ingress routing (default: `cloud.krewire.com` or `krewire.dev`).
- `CLOUD_DB_PATH`: SQLite database file path (default: `data/cloud.db`, or `:memory:` for ephemeral test runs).
- `CLOUD_CERT_DIR`: Directory storing TLS certificates for gateway routing (optional).
- `CLOUD_RUNNER_CONCURRENCY`: Maximum concurrent builder tasks (default: `4`).
- `AUTH_URL`: Canonical URL of the Krewire Auth server for SSO/RBAC token verification (default: `https://auth.krewire.com`).

## Running the Cloud Server Locally

Start the server in development mode:

```bash
PORT=8443 CLOUD_DB_PATH=":memory:" go run ./cmd/krewire-cloud-server
```

Verify that the health check responds:

```bash
curl -s http://127.0.0.1:8443/healthz
# Response: {"status":"healthy","time":"..."}
```

## Running via Docker

Build and run the production Alpine-based container:

```bash
docker build -t krewire-cloud -f Dockerfile .
docker run -p 8443:8443 -v cloud_data:/data krewire-cloud
```
