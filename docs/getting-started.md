# Getting Started with Krewire Auth

This guide helps developers get up and running with **Krewire Auth** locally.

## Prerequisites

- **Go**: Version 1.27.1 or newer.
- **Git**: Configured for your GitHub account.
- **SQLite / PostgreSQL**: SQLite is used by default for zero-config local development; PostgreSQL is supported via driver connection strings.
- **Docker** (optional): For containerized local development and staging verification.

## Local Setup

1. **Clone the repository** (or work within the Krewire workspace root):
   ```bash
   git clone https://github.com/krewire/auth.git
   cd auth
   ```

2. **Verify dependencies and Go workspace**:
   If developing from the monorepo workspace root:
   ```bash
   go work sync
   ```

3. **Build the server binary**:
   ```bash
   go build -o bin/krewire-auth-server ./cmd/krewire-auth-server
   ```

## Configuration & Environment Variables

Krewire Auth can be configured using environment variables:

- `PORT`: HTTP port to bind (default: `8088`).
- `AUTH_TRUST_PROXY`: Set to `true` when running behind a reverse proxy (e.g., Nginx, Envoy).
- `AUTH_DATABASE_DRIVER`: Database driver to use: `sqlite` (default) or `postgres`.
- `AUTH_DATABASE_DSN`: Database connection string or SQLite file path (default: `data/auth.db`).
- `AUTH_PUBLIC_URL`: Canonical public URL of the auth service (e.g., `https://auth.krewire.com` or `http://localhost:8088`).
- `AUTH_SESSION_SECRET`: Secret key for signing session tokens and cookies.
- `AUTH_DEV_MODE`: Set to `true` for development mode (relaxed TLS constraints, verbose logging).

## Running Locally

Run the development server directly:

```bash
PORT=8088 AUTH_DEV_MODE=true go run ./cmd/krewire-auth-server
```

Verify that the server is healthy:

```bash
curl -s http://127.0.0.1:8088/healthz
# Response: {"status":"healthy","service":"krewire-auth-server"}
```

## Running with Docker

You can build and run the production-grade multi-stage container:

```bash
docker build -t krewire-auth -f Dockerfile .
docker run -p 8088:8088 -v auth_data:/data krewire-auth
```
