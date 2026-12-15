# Multi-stage build for Rubrica
# Immagini base fissate per digest (Dependabot aggiorna tag e digest). La versione Go di
# questa riga e' anche quella della CI (test.yml/security.yml la leggono da qui).
FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS builder

# Install build dependencies for CGO (required for SQLite)
RUN apk add --no-cache gcc musl-dev sqlite-dev

WORKDIR /build

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build binary with version injection
ARG VERSION=dev
RUN CGO_ENABLED=1 GOOS=linux go build \
    -ldflags="-X main.AppVersion=${VERSION} -s -w" \
    -o rubrica \
    ./cmd/server

# Runtime stage
FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc

# PKG_REFRESH (data del giorno, da release.yml) invalida una volta al giorno il layer
# dell'upgrade: senza, la cache lo congela e le patch Alpine non entrano nel rebuild.
ARG PKG_REFRESH=
RUN echo "pkg refresh: ${PKG_REFRESH}" && apk upgrade --no-cache && \
    apk add --no-cache ca-certificates tzdata

# Create non-root user
RUN addgroup -g 1001 rubrica && \
    adduser -D -u 1001 -G rubrica rubrica

# Create data directory
RUN mkdir -p /data && chown rubrica:rubrica /data

WORKDIR /app

# Copy binary from builder
COPY --from=builder /build/rubrica .

# Copy web assets
COPY web/ ./web/

# Change ownership
RUN chown -R rubrica:rubrica /app

# Switch to non-root user
USER rubrica

# Volume for persistent data
VOLUME ["/data"]

# Expose port
EXPOSE 8080 10389

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

# Run
CMD ["./rubrica"]
