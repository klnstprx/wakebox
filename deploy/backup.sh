#!/usr/bin/env bash
# WakeBox relay SQLite backup. Intended for /etc/cron.daily on the VPS.
#
# Environment:
#   WAKEBOX_DB                     source SQLite path (default /var/lib/wakebox/wakebox.db)
#   WAKEBOX_BACKUP_DIR             local backup dir   (default /var/backups/wakebox)
#   WAKEBOX_BACKUP_REMOTE          rclone target (e.g. hetzner:wakebox-backup); empty = skip upload
#   WAKEBOX_BACKUP_RETENTION_DAYS  prune local .bak.gz older than N days (default 7)

set -euo pipefail

: "${WAKEBOX_DB:=/var/lib/wakebox/wakebox.db}"
: "${WAKEBOX_BACKUP_DIR:=/var/backups/wakebox}"
: "${WAKEBOX_BACKUP_REMOTE:=}"
: "${WAKEBOX_BACKUP_RETENTION_DAYS:=7}"

ts=$(date -u +%Y%m%dT%H%M%SZ)
mkdir -p "$WAKEBOX_BACKUP_DIR"
out="$WAKEBOX_BACKUP_DIR/wakebox-$ts.db.bak"

sqlite3 "$WAKEBOX_DB" ".backup '$out'"
gzip -f "$out"
out="$out.gz"

if [[ -n "$WAKEBOX_BACKUP_REMOTE" ]]; then
    rclone copyto "$out" "$WAKEBOX_BACKUP_REMOTE/$(basename "$out")"
fi

find "$WAKEBOX_BACKUP_DIR" -name 'wakebox-*.db.bak.gz' \
    -type f -mtime "+$WAKEBOX_BACKUP_RETENTION_DAYS" -delete
