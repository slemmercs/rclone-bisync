#!/usr/bin/env bash
set -euo pipefail

PUID="${PUID:-1000}"
PGID="${PGID:-1000}"
RCLONE_DIR="/config/rclone"
HUB_DIR="/config/bisync-hub"
RCLONE_CONFIG="${RCLONE_CONFIG:-${RCLONE_DIR}/rclone.conf}"
ENV_FILE="${BISYNC_ENV_FILE:-${HUB_DIR}/bisync.env}"
START_RCLONE_RCD="${START_RCLONE_RCD:-true}"
RC_HOST="${RC_HOST:-127.0.0.1}"
RC_PORT="${RC_PORT:-5572}"
RC_USER="${RC_USER:-bisync}"
DASHBOARD_HOST="${DASHBOARD_HOST:-0.0.0.0}"
DASHBOARD_PORT="${DASHBOARD_PORT:-8080}"
MCP_ENABLED="${MCP_ENABLED:-true}"
MCP_HOST="${MCP_HOST:-127.0.0.1}"
MCP_PORT="${MCP_PORT:-8081}"

export HOME="${HOME:-${HUB_DIR}}"
export XDG_CONFIG_HOME="${XDG_CONFIG_HOME:-/config}"
export RCLONE_CONFIG
export BISYNC_HEADLESS="${BISYNC_HEADLESS:-true}"

# --- 1. Configure runtime group/user matching PUID:PGID ---
if ! getent group "${PGID}" >/dev/null 2>&1; then
    groupadd --gid "${PGID}" bisync
fi
if ! getent passwd "${PUID}" >/dev/null 2>&1; then
    useradd --uid "${PUID}" --gid "${PGID}" --home-dir "${HUB_DIR}" --no-create-home --shell /usr/sbin/nologin bisync
fi

# --- 2. Ensure directories exist with NAS/ACL-safe permissions ---
mkdir -p "${RCLONE_DIR}" "${HUB_DIR}" "${HUB_DIR}/logs" /data 2>/dev/null || true

if ! chown "${PUID}:${PGID}" "${HUB_DIR}" "${HUB_DIR}/logs" 2>/dev/null; then
    echo "WARN: chown on ${HUB_DIR} skipped (filesystem ACLs or read-only mount active)"
fi
if ! chmod 0700 "${HUB_DIR}" "${HUB_DIR}/logs" 2>/dev/null; then
    echo "WARN: chmod 0700 on ${HUB_DIR} skipped (filesystem ACLs active, e.g. TrueNAS ZFS aclmode=restricted or Synology ACL)"
fi

if [ -d "${RCLONE_DIR}" ]; then
    if [ ! -w "${RCLONE_DIR}" ]; then
        echo "WARN: ${RCLONE_DIR} is NOT writable! OAuth token refresh (Google Drive/OneDrive/Dropbox) requires a read-write (:rw) local mount."
    else
        chown "${PUID}:${PGID}" "${RCLONE_DIR}" 2>/dev/null || echo "WARN: chown on ${RCLONE_DIR} skipped (filesystem ACLs active)"
        chmod 0700 "${RCLONE_DIR}" 2>/dev/null || echo "WARN: chmod 0700 on ${RCLONE_DIR} skipped (filesystem ACLs active)"
    fi
fi

# --- 3. Guard against Windows SMB UTF-8 BOM / CRLF in rclone.conf ---
if [ -f "${RCLONE_CONFIG}" ]; then
    if [ -w "${RCLONE_CONFIG}" ]; then
        if head -c 3 "${RCLONE_CONFIG}" | grep -q $'\xef\xbb\xbf'; then
            echo "WARN: Stripping UTF-8 BOM from ${RCLONE_CONFIG}"
            sed -i '1s/^\xEF\xBB\xBF//' "${RCLONE_CONFIG}" || echo "WARN: failed to strip UTF-8 BOM from ${RCLONE_CONFIG}"
        fi
        if grep -q $'\r$' "${RCLONE_CONFIG}"; then
            echo "WARN: Normalizing CRLF line endings to LF in ${RCLONE_CONFIG}"
            sed -i 's/\r$//' "${RCLONE_CONFIG}" || echo "WARN: failed to normalize CRLF in ${RCLONE_CONFIG}"
        fi
        chown "${PUID}:${PGID}" "${RCLONE_CONFIG}" 2>/dev/null || true
        chmod 0600 "${RCLONE_CONFIG}" 2>/dev/null || echo "WARN: chmod 0600 on ${RCLONE_CONFIG} skipped (filesystem ACLs active)"
    else
        echo "WARN: ${RCLONE_CONFIG} is read-only; OAuth token refresh and CRLF/BOM normalization skipped."
    fi
fi

# --- 4. Ensure bisync.env exists with sane container defaults ---
if [ ! -f "${ENV_FILE}" ] && [ -w "${HUB_DIR}" ]; then
    cat >"${ENV_FILE}" <<EOF
RC_URL=http://${RC_HOST}:${RC_PORT}
RC_USER=${RC_USER}
RC_PASS=${RC_PASS:-}
DASHBOARD_HOST=${DASHBOARD_HOST}
DASHBOARD_PORT=${DASHBOARD_PORT}
MCP_PORT=${MCP_PORT}
EOF
    chown "${PUID}:${PGID}" "${ENV_FILE}" 2>/dev/null || true
    chmod 0600 "${ENV_FILE}" 2>/dev/null || true
fi

# --- 5. Determine command arguments ---
if [ "$#" -gt 0 ]; then
    HUB_ARGS=("$@")
else
    HUB_ARGS=(
        dashboard
        --host "${DASHBOARD_HOST}"
        --port "${DASHBOARD_PORT}"
        --mcp="${MCP_ENABLED}"
        --mcp-host "${MCP_HOST}"
        --mcp-port "${MCP_PORT}"
        --env-file "${ENV_FILE}"
    )
fi

# If user explicitly runs a non-dashboard subcommand (version, backup, etc.) or disables embedded rcd, exec directly
if [ "${START_RCLONE_RCD}" != "true" ] || { [ "$#" -gt 0 ] && [ "$1" != "dashboard" ]; }; then
    exec gosu "${PUID}:${PGID}" /usr/local/bin/bisync-hub "${HUB_ARGS[@]}"
fi

# --- 6. Single-container mode: supervise rclone rcd + bisync-hub with graceful SIGTERM ---
if [ -z "${RC_PASS:-}" ]; then
    echo "ERROR: RC_PASS must be set when START_RCLONE_RCD=true." >&2
    exit 1
fi

RCD_PID=""
HUB_PID=""
SHUTTING_DOWN=0

shutdown() {
    if [ "${SHUTTING_DOWN}" -eq 1 ]; then
        return 0
    fi
    SHUTTING_DOWN=1
    echo "INFO: Received shutdown signal; stopping bisync-hub first..."
    if [ -n "${HUB_PID}" ] && kill -0 "${HUB_PID}" 2>/dev/null; then
        kill -TERM "${HUB_PID}" 2>/dev/null || true
        wait "${HUB_PID}" 2>/dev/null || true
    fi
    if [ -n "${RCD_PID}" ] && kill -0 "${RCD_PID}" 2>/dev/null; then
        echo "INFO: Stopping rclone rcd..."
        kill -TERM "${RCD_PID}" 2>/dev/null || true
        wait "${RCD_PID}" 2>/dev/null || true
    fi
}

trap shutdown TERM INT

gosu "${PUID}:${PGID}" /usr/local/bin/rclone rcd \
    --rc-addr "${RC_HOST}:${RC_PORT}" \
    --rc-user "${RC_USER}" \
    --rc-pass "${RC_PASS}" \
    --config "${RCLONE_CONFIG}" \
    --rc-no-auth=false \
    --rc-serve=false \
    --log-level "${RCLONE_LOG_LEVEL:-NOTICE}" &
RCD_PID=$!

# Wait up to 15s for rclone rcd loopback listener
for _ in $(seq 1 30); do
    if ! kill -0 "${RCD_PID}" 2>/dev/null; then
        echo "ERROR: rclone rcd exited unexpectedly during startup." >&2
        exit 1
    fi
    if curl -fsS -u "${RC_USER}:${RC_PASS}" -X POST "http://${RC_HOST}:${RC_PORT}/rc/noop" >/dev/null 2>&1; then
        break
    fi
    sleep 0.5
done

gosu "${PUID}:${PGID}" /usr/local/bin/bisync-hub "${HUB_ARGS[@]}" &
HUB_PID=$!

set +e
wait -n "${HUB_PID}" "${RCD_PID}"
EXIT_CODE=$?
set -e

shutdown
exit "${EXIT_CODE}"
