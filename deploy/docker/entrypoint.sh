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

# --- 0. Validate numeric PUID/PGID and guard against control characters ---
if ! [[ "${PUID}" =~ ^[0-9]+$ ]] || ! [[ "${PGID}" =~ ^[0-9]+$ ]]; then
    echo "ERROR: PUID and PGID must be non-negative integers (got PUID='${PUID}' PGID='${PGID}')." >&2
    exit 1
fi
if [ "${PUID}" -eq 0 ]; then
    echo "WARN: Running with PUID=0 (root) is discouraged; set a non-root UID/GID."
fi

reject_newlines() {
    local name="$1"
    local val="${2-}"
    case "${val}" in
        *$'\n'*|*$'\r'*)
            echo "ERROR: ${name} must not contain newline or carriage-return characters." >&2
            exit 1
            ;;
    esac
}

reject_newlines "RC_HOST" "${RC_HOST}"
reject_newlines "RC_PORT" "${RC_PORT}"
reject_newlines "RC_USER" "${RC_USER}"
reject_newlines "RC_PASS" "${RC_PASS:-}"
reject_newlines "DASHBOARD_HOST" "${DASHBOARD_HOST}"
reject_newlines "DASHBOARD_PORT" "${DASHBOARD_PORT}"
reject_newlines "MCP_PORT" "${MCP_PORT}"

if [ "${DASHBOARD_HOST}" = "0.0.0.0" ] && [ -z "${DASHBOARD_API_KEY:-}" ]; then
    echo "WARN: DASHBOARD_API_KEY is empty while DASHBOARD_HOST=0.0.0.0. Keep port 8080 bound to 127.0.0.1 or set DASHBOARD_API_KEY."
fi

# --- 1. Configure runtime group/user matching PUID:PGID ---
if ! getent group "${PGID}" >/dev/null 2>&1; then
    groupadd --gid "${PGID}" bisync
fi
if ! getent passwd "${PUID}" >/dev/null 2>&1; then
    useradd --uid "${PUID}" --gid "${PGID}" --home-dir "${HUB_DIR}" --no-create-home --shell /usr/sbin/nologin bisync
fi

# --- 2. Ensure directories exist with NAS/ACL-safe, symlink-safe permissions ---
mkdir -p "${RCLONE_DIR}" "${HUB_DIR}" "${HUB_DIR}/logs" /data 2>/dev/null || true

safe_dir_perms() {
    local dir="$1"
    local mode="$2"
    if [ -L "${dir}" ]; then
        echo "ERROR: Refusing to modify symlink directory ${dir} as root." >&2
        exit 1
    fi
    if [ ! -d "${dir}" ]; then
        return 0
    fi
    if ! chown "${PUID}:${PGID}" "${dir}" 2>/dev/null; then
        echo "WARN: chown on ${dir} skipped (filesystem ACLs or read-only mount active)"
    fi
    if ! chmod "${mode}" "${dir}" 2>/dev/null; then
        echo "WARN: chmod ${mode} on ${dir} skipped (filesystem ACLs active, e.g. TrueNAS ZFS aclmode=restricted or Synology ACL)"
    fi
}

safe_dir_perms "${HUB_DIR}" 0700
safe_dir_perms "${HUB_DIR}/logs" 0700

if [ -L "${RCLONE_DIR}" ]; then
    echo "ERROR: Refusing to use symlink directory ${RCLONE_DIR}." >&2
    exit 1
fi
if [ -d "${RCLONE_DIR}" ]; then
    if [ ! -w "${RCLONE_DIR}" ]; then
        echo "WARN: ${RCLONE_DIR} is NOT writable! OAuth token refresh (Google Drive/OneDrive/Dropbox) requires a read-write (:rw) local mount."
    else
        safe_dir_perms "${RCLONE_DIR}" 0700
    fi
fi

# --- 3. Guard against Windows SMB UTF-8 BOM / CRLF in rclone.conf (no symlinks) ---
if [ -L "${RCLONE_CONFIG}" ]; then
    echo "ERROR: Refusing to modify symlink ${RCLONE_CONFIG} as root." >&2
    exit 1
elif [ -f "${RCLONE_CONFIG}" ]; then
    if [ -w "${RCLONE_CONFIG}" ]; then
        chown -h "${PUID}:${PGID}" "${RCLONE_CONFIG}" 2>/dev/null || true
        chmod 0600 "${RCLONE_CONFIG}" 2>/dev/null || echo "WARN: chmod 0600 on ${RCLONE_CONFIG} skipped (filesystem ACLs active)"
        # Drop privileges before rewriting to avoid privileged symlink TOCTOU races.
        gosu "${PUID}:${PGID}" bash -c '
            set -euo pipefail
            cfg="$1"
            [ -L "$cfg" ] && exit 1
            needs_bom=0
            needs_crlf=0
            if head -c 3 "$cfg" | grep -q $'\''\xef\xbb\xbf'\''; then needs_bom=1; fi
            if grep -q $'\''\r$'\'' "$cfg"; then needs_crlf=1; fi
            if [ "$needs_bom" -eq 1 ] || [ "$needs_crlf" -eq 1 ]; then
                echo "WARN: Normalizing UTF-8 BOM/CRLF in $cfg"
                tmp="$(mktemp "$(dirname "$cfg")/.rclone.conf.XXXXXX")"
                trap '\''rm -f "$tmp"'\'' EXIT
                sed '\''1s/^\xEF\xBB\xBF//; s/\r$//'\'' "$cfg" > "$tmp"
                chmod 0600 "$tmp" 2>/dev/null || true
                mv -f "$tmp" "$cfg"
                trap - EXIT
            fi
        ' _ "${RCLONE_CONFIG}" || echo "WARN: failed to normalize BOM/CRLF in ${RCLONE_CONFIG}"
    else
        echo "WARN: ${RCLONE_CONFIG} is read-only; OAuth token refresh and CRLF/BOM normalization skipped."
    fi
fi

# --- 4. Optional one-shot auto-bootstrap from encrypted .bhub backup (only when profiles.json is missing) ---
BOOTSTRAP_BACKUP="${BISYNC_BOOTSTRAP_BACKUP:-}"
BOOTSTRAP_PASS_FILE="${BISYNC_BOOTSTRAP_PASSPHRASE_FILE:-}"
PROFILES_FILE="${PROFILES_FILE:-${HUB_DIR}/profiles.json}"

if [ -n "${BOOTSTRAP_BACKUP}" ]; then
    if [ -L "${BOOTSTRAP_BACKUP}" ]; then
        echo "ERROR: Refusing to read symlink BISYNC_BOOTSTRAP_BACKUP=${BOOTSTRAP_BACKUP}." >&2
        exit 1
    fi
    if [ ! -f "${PROFILES_FILE}" ]; then
        if [ ! -f "${BOOTSTRAP_BACKUP}" ]; then
            echo "ERROR: BISYNC_BOOTSTRAP_BACKUP file not found: ${BOOTSTRAP_BACKUP}" >&2
            exit 1
        fi
        RESTORE_ARGS=(restore --input "${BOOTSTRAP_BACKUP}" --env-file "${ENV_FILE}")
        if [ -n "${BOOTSTRAP_PASS_FILE}" ]; then
            if [ -L "${BOOTSTRAP_PASS_FILE}" ] || [ ! -f "${BOOTSTRAP_PASS_FILE}" ]; then
                echo "ERROR: Invalid BISYNC_BOOTSTRAP_PASSPHRASE_FILE: ${BOOTSTRAP_PASS_FILE}" >&2
                exit 1
            fi
            RESTORE_ARGS+=(--passphrase-file "${BOOTSTRAP_PASS_FILE}")
        elif [ -z "${BISYNC_BACKUP_PASSPHRASE:-}" ]; then
            echo "ERROR: Set BISYNC_BOOTSTRAP_PASSPHRASE_FILE or BISYNC_BACKUP_PASSPHRASE to decrypt ${BOOTSTRAP_BACKUP}." >&2
            exit 1
        fi
        echo "INFO: First boot detected (${PROFILES_FILE} missing); restoring encrypted backup from ${BOOTSTRAP_BACKUP}..."
        gosu "${PUID}:${PGID}" /usr/local/bin/bisync-hub "${RESTORE_ARGS[@]}"
        echo "INFO: Auto-bootstrap restore complete."
    else
        echo "INFO: ${PROFILES_FILE} already exists; skipping BISYNC_BOOTSTRAP_BACKUP."
    fi
fi

# --- 5. Ensure bisync.env exists with strict 0600 mode (no TOCTOU window, no symlinks) ---
if [ -L "${ENV_FILE}" ]; then
    echo "ERROR: Refusing to use symlink ${ENV_FILE}." >&2
    exit 1
fi
if [ ! -f "${ENV_FILE}" ] && [ -w "${HUB_DIR}" ]; then
    (
        umask 077
        cat >"${ENV_FILE}" <<EOF
RC_URL=http://${RC_HOST}:${RC_PORT}
RC_USER=${RC_USER}
RC_PASS=${RC_PASS:-}
DASHBOARD_HOST=${DASHBOARD_HOST}
DASHBOARD_PORT=${DASHBOARD_PORT}
MCP_PORT=${MCP_PORT}
EOF
    )
    chown -h "${PUID}:${PGID}" "${ENV_FILE}" 2>/dev/null || true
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

RCLONE_RC_PASS="${RC_PASS}" \
gosu "${PUID}:${PGID}" /usr/local/bin/rclone rcd \
    --rc-addr "${RC_HOST}:${RC_PORT}" \
    --rc-user "${RC_USER}" \
    --config "${RCLONE_CONFIG}" \
    --rc-no-auth=false \
    --rc-serve=false \
    --log-level "${RCLONE_LOG_LEVEL:-NOTICE}" &
RCD_PID=$!

# Escape backslashes and double quotes for curl -K config syntax (avoids credentials in /proc/<pid>/cmdline)
curl_escape() {
    local s="$1"
    s="${s//\\/\\\\}"
    s="${s//\"/\\\"}"
    printf '%s' "${s}"
}

CURL_RC_USER="$(curl_escape "${RC_USER}")"
CURL_RC_PASS="$(curl_escape "${RC_PASS}")"

# Wait up to 15s for rclone rcd loopback listener
for _ in $(seq 1 30); do
    if ! kill -0 "${RCD_PID}" 2>/dev/null; then
        echo "ERROR: rclone rcd exited unexpectedly during startup." >&2
        exit 1
    fi
    if printf 'user = "%s:%s"\n' "${CURL_RC_USER}" "${CURL_RC_PASS}" | curl -fsS -K - -X POST "http://${RC_HOST}:${RC_PORT}/rc/noop" >/dev/null 2>&1; then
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
