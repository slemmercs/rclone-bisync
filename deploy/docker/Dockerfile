# syntax=docker/dockerfile:1.7

ARG GO_VERSION=1.26
ARG RCLONE_VERSION=v1.76.1
ARG RCLONE_SHA256_AMD64=76e009a1d5d9325eeec3f9e0f6140c48f7b06a8cc66cec4d8ce8f1024ffa6c31
ARG RCLONE_SHA256_ARM64=3eef4b7ed3f71f9d8c37ab63939caafb35f61441819bb91c53b4ce5c1181c698
ARG APP_VERSION=dev

# --- Stage 1: Static Go Build (embedded dashboard/frontend/dist) ---
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-trixie@sha256:b2c8c53becd3d01a624909c470eb30447fd04bbdd6785b24dfc6ec9842f73045 AS builder

ARG TARGETOS
ARG TARGETARCH
ARG APP_VERSION

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS="${TARGETOS:-linux}" GOARCH="${TARGETARCH:-amd64}" \
    go build -trimpath -ldflags="-s -w -X main.Version=${APP_VERSION}" \
    -o /out/bisync-hub .

# --- Stage 2: Fetch pinned & SHA-256 verified rclone binary for target arch ---
FROM --platform=$BUILDPLATFORM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS rclone-fetcher

ARG TARGETARCH
ARG RCLONE_VERSION
ARG RCLONE_SHA256_AMD64
ARG RCLONE_SHA256_ARM64

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl unzip \
    && rm -rf /var/lib/apt/lists/*

RUN set -eux; \
    arch="${TARGETARCH:-amd64}"; \
    case "${arch}" in \
        amd64) expected_sha="${RCLONE_SHA256_AMD64}" ;; \
        arm64) expected_sha="${RCLONE_SHA256_ARM64}" ;; \
        *) echo "ERROR: Unsupported architecture: ${arch}" >&2; exit 1 ;; \
    esac; \
    url="https://downloads.rclone.org/${RCLONE_VERSION}/rclone-${RCLONE_VERSION}-linux-${arch}.zip"; \
    curl -fsSL "${url}" -o /tmp/rclone.zip; \
    echo "${expected_sha}  /tmp/rclone.zip" | sha256sum -c -; \
    unzip -q /tmp/rclone.zip -d /tmp; \
    mv "/tmp/rclone-${RCLONE_VERSION}-linux-${arch}/rclone" /out_rclone; \
    chmod 0755 /out_rclone; \
    rm -rf /tmp/rclone.zip "/tmp/rclone-${RCLONE_VERSION}-linux-${arch}"

# --- Stage 3: Minimal unprivileged runtime (no fuse3) ---
FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979

ARG APP_VERSION
LABEL org.opencontainers.image.title="Bisync Hub" \
      org.opencontainers.image.description="Self-hosted control plane for rclone bisync with Web Dashboard, MCP server, and encrypted backups." \
      org.opencontainers.image.source="https://github.com/slemmercs/rclone-bisync" \
      org.opencontainers.image.version="${APP_VERSION}" \
      org.opencontainers.image.licenses="MIT"

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
       ca-certificates \
       curl \
       gosu \
       tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /config/rclone /config/bisync-hub /data

COPY --from=builder /out/bisync-hub /usr/local/bin/bisync-hub
COPY --from=rclone-fetcher /out_rclone /usr/local/bin/rclone
COPY deploy/docker/entrypoint.sh /usr/local/bin/entrypoint.sh

RUN chmod 0755 /usr/local/bin/bisync-hub /usr/local/bin/rclone /usr/local/bin/entrypoint.sh

ENV PUID=1000 \
    PGID=1000 \
    TZ=UTC \
    HOME=/config/bisync-hub \
    XDG_CONFIG_HOME=/config \
    RCLONE_CONFIG=/config/rclone/rclone.conf \
    ALLOWED_LOCAL_ROOTS=/data \
    BISYNC_HEADLESS=true \
    START_RCLONE_RCD=true \
    RC_HOST=127.0.0.1 \
    RC_PORT=5572 \
    RC_USER=bisync \
    DASHBOARD_HOST=0.0.0.0 \
    DASHBOARD_PORT=8080 \
    MCP_ENABLED=true \
    MCP_HOST=127.0.0.1 \
    MCP_PORT=8081

EXPOSE 8080 8081

VOLUME ["/config/rclone", "/config/bisync-hub", "/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD curl -fsS "http://127.0.0.1:${DASHBOARD_PORT:-8080}/api/health" >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
CMD []
