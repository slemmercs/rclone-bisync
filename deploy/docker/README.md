# Bisync Hub — Docker & NAS Deployment Guide

Official unprivileged multi-arch (`linux/amd64`, `linux/arm64`) container image published to:

```text
ghcr.io/slemmercs/rclone-bisync:latest
```

The image contains the static `bisync-hub` binary (with embedded dashboard UI), a pinned `rclone` (`v1.76.1`), `gosu`, `curl`, and `tzdata`. It does **not** include `fuse3` and requires **no** `privileged`, `SYS_ADMIN`, or `/dev/fuse` capabilities.

---

## Quick Start

```bash
cp .env.example .env
# Edit .env and set a strong RC_PASS (and optionally DASHBOARD_API_KEY)
mkdir -p config/rclone config/bisync-hub data
# Copy your existing rclone.conf into config/rclone/rclone.conf (read-write)
docker compose up -d
```

Check health:

```bash
docker compose ps
curl -fsS http://127.0.0.1:8080/api/health
```

---

## NAS Platform Presets & Storage Notes

| Platform | Default `PUID:PGID` | Filesystem Notes |
| :--- | :--- | :--- |
| **Synology DSM** | `1026:100` | Shared Folders may enforce Synology ACLs (`synoacltool`). The entrypoint soft-fails `chmod`/`chown` with a warning instead of crash-looping. |
| **TrueNAS SCALE** | `568:568` | Use the **Apps** dataset preset (`aclmode=passthrough`). Under `aclmode=restricted`, ZFS rejects `chmod`; the entrypoint logs a warning and continues. |
| **Unraid** | `99:100` | Mount `/config/bisync-hub` to `/mnt/cache/appdata/...` or an **Exclusive Share** rather than `/mnt/user/...` so SQLite WAL (`audit.db`) does not traverse `shfs` FUSE. |

---

## `rclone.conf` & OAuth Token Refresh Rules

1. **Always mount `/config/rclone` as read-write (`:rw`).** Providers like Google Drive, OneDrive, Dropbox, and Box refresh OAuth tokens via `rclone.conf.lock` + atomic `rename()`. A `:ro` mount fails as soon as the token expires (~60 min).
2. **Keep `/config/rclone` on local block/flash storage (never NFS).** Both `rclone rcd` and spawned `rclone bisync` subprocesses lock the same `rclone.conf.lock`.
3. **Windows SMB edits:** If `rclone.conf` is writable, the entrypoint automatically strips UTF-8 BOM headers and converts CRLF (`\r\n`) endings to LF (`\n`).

---

## Notifications in Headless / Container Mode

Desktop notifications (`notify-send`) are **automatically suppressed** when running inside a container (`/.dockerenv`, `/run/.containerenv`, or `BISYNC_HEADLESS=true`).

Instead, configure either:

### 1. Apprise / Webhook Alerts

Point `WEBHOOK_URL` at an [Apprise API](https://github.com/caronc/apprise-api) sidecar or any HTTP webhook endpoint (`WEBHOOK_MODE=apprise` or custom template):

```env
WEBHOOK_URL=http://apprise:8000/notify/apprise
WEBHOOK_MODE=apprise
WEBHOOK_FORMAT=text
WEBHOOK_TIMEOUT=10
```

### 2. Dead-Man's Switch Watchdog

Configure `WATCHDOG_PING_URL` for Healthchecks.io, Uptime Kuma push monitors, or Cronitor:

```env
WATCHDOG_PING_URL=https://hc-ping.com/your-check-uuid
WATCHDOG_TIMEOUT=5
```

---

## Reverse Proxy Example (Traefik + Self-Signed TLS + `X-API-Key`)

For LAN/homelab HTTPS access without exposing port `8080` directly, use [`docker-compose.traefik.yml`](./docker-compose.traefik.yml).

### 1. Generate a Self-Signed Certificate (with SAN)

```bash
mkdir -p traefik/certs
openssl req -x509 -nodes -days 825 -newkey rsa:2048 \
  -keyout traefik/certs/bisync.key \
  -out traefik/certs/bisync.crt \
  -subj "/CN=bisync.local" \
  -addext "subjectAltName=DNS:bisync.local,DNS:localhost,IP:127.0.0.1"
```

### 2. Create `traefik/dynamic.yml` (`chmod 0600`)

`docker-compose.traefik.yml` does **not** mount `/var/run/docker.sock` and does **not** put `DASHBOARD_API_KEY` in container labels. Routing, TLS, Basic Auth, and upstream `X-API-Key` injection all live in a private `dynamic.yml` file:

```yaml
tls:
  certificates:
    - certFile: /certs/bisync.crt
      keyFile: /certs/bisync.key
  stores:
    default:
      defaultCertificate:
        certFile: /certs/bisync.crt
        keyFile: /certs/bisync.key

http:
  routers:
    bisync:
      rule: "Host(`bisync.local`)"
      entryPoints:
        - websecure
      tls: {}
      middlewares:
        - bisync-auth
        - bisync-apikey
      service: bisync
  middlewares:
    bisync-auth:
      basicAuth:
        # Generate with: htpasswd -nB admin
        users:
          - "admin:$2y$05$replace-with-bcrypt-hash"
    bisync-apikey:
      headers:
        customRequestHeaders:
          X-API-Key: "replace-with-same-value-as-DASHBOARD_API_KEY"
  services:
    bisync:
      loadBalancer:
        servers:
          - url: "http://bisync-hub:8080"
```

Lock down permissions:

```bash
chmod 0600 traefik/dynamic.yml traefik/certs/bisync.key
```

### 3. Configure `.env`

In addition to `RC_PASS`, set:

```env
PUBLIC_HOST=bisync.local
DASHBOARD_API_KEY=replace-with-same-value-as-in-dynamic-yml
```

### 4. How `X-API-Key` & Host Validation Work

- **`DASHBOARD_API_KEY` header:** When `DASHBOARD_API_KEY` is set, `bisync-hub` requires **either** `X-API-Key: <key>` **or** `Authorization: Bearer <key>` on every `/api/*` request (verified in constant time).
- **Direct loopback healthcheck exemption:** `GET /api/health` from `127.0.0.1` / `::1` **without** `X-Forwarded-For`, `X-Real-IP`, or `Forwarded` headers remains exempt so Docker's `HEALTHCHECK` passes without the key.
- **Avoid double-auth prompts in browsers:** Because browsers cannot automatically attach `X-API-Key` to UI requests, `traefik/dynamic.yml` terminates user authentication at Traefik (`basicAuth` middleware — or swap in Authelia/Authentik `forwardAuth`) and then injects `X-API-Key` upstream via `customRequestHeaders`.
- **No Docker socket / no secret labels:** Traefik runs with zero `/var/run/docker.sock` access and `DASHBOARD_API_KEY` never appears in `docker inspect` container labels.
- **Host / Origin allowlist:** `bisync-hub` allows `localhost`, `*.local`, `*.lan`, private RFC1918 IPs, and Tailscale `100.64.0.0/10` automatically. For any other reverse-proxy domain (e.g., `bisync.home.arpa` or `bisync.example.com`), set `PUBLIC_HOST` or comma-separated `ALLOWED_HOSTS` (supports `*.domain` wildcards).
- **Do not** expose `bisync-hub` port `8080` directly on the host when Traefik is injecting `X-API-Key` behind Basic Auth; keep `bisync-hub` solely on the `bisync-proxy` Docker network.

### 5. Start the Stack

```bash
docker compose -f docker-compose.traefik.yml up -d
```

Then open `https://bisync.local` (accept the self-signed certificate warning, or trust `traefik/certs/bisync.crt` on your client OS).

---

## Zero-UI Provisioning (Seed Config Without Using the Dashboard)

You can get a fresh container up and running with your existing profiles and settings in **three ways**:

### Option 1: Direct Bind-Mount (Simplest)

Place your existing files directly into the mounted host folders before starting:

```text
./config/
├── rclone/
│   └── rclone.conf          # your remotes (always mount :rw for OAuth token refresh)
└── bisync-hub/
    ├── bisync.env           # global settings (entrypoint keeps it if already present)
    ├── profiles.json        # all sync profiles & schedules
    ├── rc-secrets.env       # optional RC secrets
    └── audit.db             # optional audit history
```

Then start normally:

```bash
docker compose up -d
```

### Option 2: One-Shot CLI `restore` from an Encrypted `.bhub` Backup

If you exported an encrypted `.bhub` bundle from **Settings → Backup**, restore it once before starting the daemon. The passphrase is read from `--passphrase-file`, `BISYNC_BACKUP_PASSPHRASE`, or stdin (never as a plaintext CLI flag):

```bash
# 1. Restore into ./config/bisync-hub
docker compose run --rm \
  -v "$(pwd)/my-backup.bhub:/tmp/backup.bhub:ro" \
  -v "$(pwd)/passphrase.txt:/tmp/pass.txt:ro" \
  bisync-hub restore \
    --input /tmp/backup.bhub \
    --passphrase-file /tmp/pass.txt \
    --env-file /config/bisync-hub/bisync.env

# 2. Place your rclone.conf (not stored inside .bhub)
cp /path/to/rclone.conf ./config/rclone/rclone.conf

# 3. Start normally
docker compose up -d
```

### Option 3: Auto-Bootstrap on First Boot (`docker-compose.yml`)

Set `BISYNC_BOOTSTRAP_BACKUP` and `BISYNC_BOOTSTRAP_PASSPHRASE_FILE` so `entrypoint.sh` automatically runs `bisync-hub restore` as `PUID:PGID` on first boot. Once `/config/bisync-hub/profiles.json` exists, subsequent restarts automatically skip the restore:

```yaml
services:
  bisync-hub:
    environment:
      # ...existing env...
      BISYNC_BOOTSTRAP_BACKUP: /bootstrap/my-backup.bhub
      BISYNC_BOOTSTRAP_PASSPHRASE_FILE: /bootstrap/passphrase.txt
    volumes:
      - ./config/rclone:/config/rclone:rw
      - ./config/bisync-hub:/config/bisync-hub:rw
      - ./data:/data:rw
      - ./my-backup.bhub:/bootstrap/my-backup.bhub:ro
      - ./passphrase.txt:/bootstrap/passphrase.txt:ro
```

> **Note:** Encrypted `.bhub` backups include `profiles.json`, `bisync.env`, `rc-secrets.env`, and `audit.db`. They do **not** include `rclone.conf`, so always provide `./config/rclone/rclone.conf` separately on a `:rw` mount.

---

## Graceful Shutdown

`stop_grace_period: 60s` allows the entrypoint to send `SIGTERM` to `bisync-hub` first (releasing POSIX advisory locks and flushing SQLite WAL cleanly) before stopping the embedded `rclone rcd` daemon.
