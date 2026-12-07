# ── Stage 1: Build binary ───────────────────────────────────────────────────
FROM golang:1.27-alpine AS builder

WORKDIR /workspace

COPY krewire/ ./krewire/
COPY hub/ ./hub/
COPY agent/ ./agent/
COPY ui/ ./ui/
COPY tui/ ./tui/
COPY krew/ ./krew/
COPY auth/ ./auth/

WORKDIR /workspace/auth
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/krewire-auth-server ./server
RUN cd /workspace/krew && CGO_ENABLED=0 go build -o /bin/krew ./cli
RUN cd /workspace/auth/landing && /bin/krew build

# ── Stage 2: Runtime ─────────────────────────────────────────────────────────
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata wget sqlite-libs

WORKDIR /app
COPY --from=builder /bin/krewire-auth-server /app/krewire-auth-server
COPY --from=builder /workspace/auth/landing/.krewire/build/ /app/landing/

RUN mkdir -p /data

EXPOSE 8088

# AUTH_COOKIE_DOMAIN=.krewire.com is an explicit opt-in for the hosted
# deployment, where cloud.krewire.com reads the session set by
# auth.krewire.com. It shares the session token with every *.krewire.com
# host, so any host serving third-party code must strip krewire_session.
# Unset it (host-only cookie, the daemon default) for other deployments.
ENV PORT=8088 \
    AUTH_TRUST_PROXY=true \
    AUTH_DATABASE_DRIVER=sqlite \
    AUTH_DATABASE_DSN=/data/auth.db \
    AUTH_COOKIE_DOMAIN=.krewire.com \
    AUTH_PUBLIC_URL=https://auth.krewire.com \
    AUTH_LANDING_DIR=/app/landing

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget --quiet --tries=1 --spider http://127.0.0.1:8088/healthz || exit 1

ENTRYPOINT ["/app/krewire-auth-server"]
