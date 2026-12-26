# syntax=docker/dockerfile:1.7
# ── Build stage ──────────────────────────────────────────────────────────────
FROM rust:1.97-slim-bookworm AS builder

RUN apt-get update && apt-get install -y --no-install-recommends \
    pkg-config libsqlite3-dev && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /build

COPY gateway/Cargo.toml gateway/Cargo.lock ./
COPY gateway/src ./src

# BuildKit cache mounts speed up rebuilds without dummy main.rs stubs or
# error-swallowing `|| true` workarounds.
RUN --mount=type=cache,target=/usr/local/cargo/registry \
    --mount=type=cache,target=/usr/local/cargo/git \
    --mount=type=cache,target=/build/target \
    cargo build --release --locked && \
    cp /build/target/release/yummi-gateway /usr/local/bin/yummi-gateway

# ── Runtime stage ─────────────────────────────────────────────────────────────
FROM debian:bookworm-slim

# nftables: for FORWARD chain and NAT rules
# iproute2: ip(8) utilities
# libsqlite3-0: audit database
# ca-certificates: TLS roots for future mTLS
RUN apt-get update && apt-get install -y --no-install-recommends \
    nftables \
    iproute2 \
    libsqlite3-0 \
    ca-certificates && \
    rm -rf /var/lib/apt/lists/*

# Directories for audit DB, IPC socket, and config
RUN mkdir -p /var/lib/yummi/gateway /run/yummi /etc/yummi

COPY --from=builder /usr/local/bin/yummi-gateway /usr/local/bin/yummi-gateway
COPY gateway/config/default.yaml /etc/yummi/gateway.yaml

# gateway runs as root — required for CAP_NET_ADMIN (nftables management).
# Security is enforced via cap_drop + cap_add in docker-compose.yml.
WORKDIR /root

HEALTHCHECK --interval=10s --timeout=5s --retries=6 --start-period=15s \
    CMD test -S /run/yummi/gateway.sock

ENTRYPOINT ["/usr/local/bin/yummi-gateway", "--config", "/etc/yummi/gateway.yaml"]
