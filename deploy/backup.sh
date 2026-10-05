#!/usr/bin/env bash
# WakeBox relay SQLite backup. Intended to run from wakebox-backup.service.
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

if [[ ! "$WAKEBOX_BACKUP_RETENTION_DAYS" =~ ^[0-9]+$ ]]; then
    echo "WAKEBOX_BACKUP_RETENTION_DAYS must be a non-negative integer" >&2
    exit 2
fi

umask 077
install -d -m 700 "$WAKEBOX_BACKUP_DIR"

if [[ ! -r "$WAKEBOX_DB" ]]; then
    echo "database is not readable: $WAKEBOX_DB" >&2
    exit 1
fi

ts=$(date -u +%Y%m%dT%H%M%SZ)
out="$WAKEBOX_BACKUP_DIR/wakebox-$ts.db.bak"

sqlite3 "$WAKEBOX_DB" ".backup '$out'"

# Validate the copied database before compressing it. This catches an
# incomplete/corrupt backup while the source remains available for retry.
if [[ "$(sqlite3 "$out" 'PRAGMA integrity_check;')" != "ok" ]]; then
    rm -f "$out"
    echo "backup integrity check failed" >&2
    exit 1
fi

gzip -f "$out"
out="$out.gz"

if [[ -n "$WAKEBOX_BACKUP_REMOTE" ]]; then
    rclone copyto "$out" "$WAKEBOX_BACKUP_REMOTE/$(basename "$out")"
fi

find "$WAKEBOX_BACKUP_DIR" -name 'wakebox-*.db.bak.gz' \
    -type f -mtime "+$WAKEBOX_BACKUP_RETENTION_DAYS" -delete
