# Krewire PostgreSQL 16 Alpine Database Container (PaaS Core)
FROM postgres:16-alpine

LABEL maintainer="Krewire Team <team@krewire.com>"
LABEL org.opencontainers.image.title="krewire-db"
LABEL org.opencontainers.image.description="PostgreSQL database container built for Krewire Cloud PaaS"

# Copy initialization script
COPY krewire.sql /docker-entrypoint-initdb.d/01-krewire.sql

# Expose default PostgreSQL port
EXPOSE 5432

# Health check
HEALTHCHECK --interval=5s --timeout=5s --retries=5 --start-period=5s \
    CMD pg_isready -U ${POSTGRES_USER:-postgres} -d ${POSTGRES_DB:-postgres}
