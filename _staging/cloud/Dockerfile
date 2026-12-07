# ── Stage 1: Build binary ───────────────────────────────────────────────────
FROM golang:1.27-alpine AS builder

WORKDIR /workspace

COPY go.work ./
RUN go work edit -dropuse=./krewire.com
COPY krewire/ ./krewire/
COPY auth/ ./auth/
COPY cloud/ ./cloud/
COPY dash/ ./dash/
COPY krew/ ./krew/
COPY ui/ ./ui/
COPY tui/ ./tui/

WORKDIR /workspace/cloud
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/krewire-cloud-server ./cmd/krewire-cloud-server
RUN CGO_ENABLED=0 go build -o /bin/krew ../krew/cmd/krew
RUN cd apps/landing && /bin/krew build

# ── Stage 2: Runtime ─────────────────────────────────────────────────────────
# Cloud runs `go build` for every deployment and `git clone` for webhook
# deployments, so the runtime image needs the Go toolchain and git.
FROM golang:1.27-alpine

RUN apk add --no-cache ca-certificates tzdata wget sqlite-libs git \
 && addgroup -S -g 10001 workload \
 && adduser -S -D -H -u 10001 -G workload -h /tmp workload

WORKDIR /app
COPY --from=builder /bin/krewire-cloud-server /app/krewire-cloud-server
COPY --from=builder /workspace/cloud/apps/landing/.krewire/build/ /app/landing/
COPY --from=builder /workspace/cloud/apps/landing/shared/ /app/landing/shared/

RUN mkdir -p /data/src

EXPOSE 8443

ENV PORT=8443 \
    CLOUD_DOMAIN=cloud.krewire.com \
    CLOUD_DB_PATH=/data/cloud.db \
    CLOUD_LANDING_DIR=/app/landing \
    CLOUD_SOURCE_ROOT=/data/src \
    CLOUD_WORKLOAD_UID=10001 \
    CLOUD_WORKLOAD_GID=10001 \
    CLOUD_WORKLOAD_HOME=/tmp \
    AUTH_URL=https://auth.krewire.com

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget --quiet --tries=1 --spider http://127.0.0.1:8443/healthz || exit 1

ENTRYPOINT ["/app/krewire-cloud-server"]
