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

## Graceful Shutdown

`stop_grace_period: 60s` allows the entrypoint to send `SIGTERM` to `bisync-hub` first (releasing POSIX advisory locks and flushing SQLite WAL cleanly) before stopping the embedded `rclone rcd` daemon.
