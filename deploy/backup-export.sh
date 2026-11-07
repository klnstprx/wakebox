#!/usr/bin/env bash
# Mirror the daily relay backups into a directory the off-site pull user can
# read. Runs as ExecStartPost of wakebox-backup.service (backup-export.conf).
#
# The backup directory itself stays root-only (0700); only finished, verified
# daily archives are copied here as root:wbpull 0640. Files pruned from the
# backup directory are pruned here too; the NAS keeps its own longer history.
#
# Install:
#   sudo install -m 0755 deploy/backup-export.sh /usr/local/sbin/wakebox-backup-export
#
# Environment:
#   WAKEBOX_BACKUP_DIR    source  (default /var/backups/wakebox)
#   WAKEBOX_EXPORT_DIR    export  (default /var/backups/wakebox-export)
#   WAKEBOX_EXPORT_GROUP  reader  (default wbpull)

set -euo pipefail

: "${WAKEBOX_BACKUP_DIR:=/var/backups/wakebox}"
: "${WAKEBOX_EXPORT_DIR:=/var/backups/wakebox-export}"
: "${WAKEBOX_EXPORT_GROUP:=wbpull}"

install -d -m 0750 -o root -g "$WAKEBOX_EXPORT_GROUP" "$WAKEBOX_EXPORT_DIR"
shopt -s nullglob

for src in "$WAKEBOX_BACKUP_DIR"/wakebox-*.db.bak.gz; do
    dst="$WAKEBOX_EXPORT_DIR/$(basename "$src")"
    [[ -e "$dst" ]] && continue
    # Write under a hidden name and rename, so a concurrent pull never sees a
    # partial file under the final name.
    tmp="$WAKEBOX_EXPORT_DIR/.tmp-$(basename "$src")"
    # -p keeps the backup's mtime, which the NAS uses for its retention.
    install -p -m 0640 -o root -g "$WAKEBOX_EXPORT_GROUP" "$src" "$tmp"
    mv -f "$tmp" "$dst"
done

for dst in "$WAKEBOX_EXPORT_DIR"/wakebox-*.db.bak.gz; do
    [[ -e "$WAKEBOX_BACKUP_DIR/$(basename "$dst")" ]] || rm -f "$dst"
done
