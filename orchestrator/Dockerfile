# syntax=docker/dockerfile:1.7
# --- Build stage ---
# Must track orchestrator/go.mod's own `go` directive exactly — GOTOOLCHAIN
# defaults to local in this image, so `go mod download` hard-fails instead of
# auto-fetching a newer toolchain if this tag falls behind go.mod's floor
# (a go.mod bump once broke the v1.1.0 image publish with exactly that error;
# ci.yml's images job now builds every published image on each push).
FROM golang:1.27.5-trixie AS builder

WORKDIR /build

# Cache dependencies separately (BuildKit cache mount makes downloads resumable
# across transient proxy.golang.org resets and speeds up rebuilds).
COPY orchestrator/go.mod orchestrator/go.sum ./
COPY shared/go.mod shared/go.sum /shared/
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

# Build binary (CGO required for go-sqlite3)
COPY shared/ /shared/
COPY orchestrator/ ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 GOOS=linux go build \
    -trimpath \
    -ldflags "-s -w" \
    -o /bin/yummi-orchestrator \
    ./cmd/orchestrator

# --- Runtime stage ---
# debian:trixie-slim ships `docker-cli` (client binary only) without pulling in
# the full Docker daemon (`docker.io`) into the orchestrator container.
FROM debian:trixie-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    docker-cli \
    ca-certificates \
    curl \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /bin/yummi-orchestrator /usr/local/bin/yummi-orchestrator
COPY persona /persona

RUN mkdir -p /var/lib/yummi/orchestrator

EXPOSE 9080

# orchestrator runs as root to access Docker socket; capabilities are dropped in compose.
ENTRYPOINT ["/usr/local/bin/yummi-orchestrator"]
