#!/usr/bin/env bash
# SSH forced command for the off-site pull user (wbpull). Its authorized_keys
# entry looks like:
#
#   restrict,from="<NAS tailnet IP>",command="/usr/local/sbin/wakebox-backup-serve" ssh-ed25519 AAAA... nas
#
# Exactly two requests are allowed:
#   rsync (read-only) of /var/backups/wakebox-export, enforced by rrsync -ro
#   "report-ok <archive>" after the NAS has verified its copy; this only writes
#       a journal line (tag wakebox-backup-offsite) that the dashboard reads.
# Anything else is refused. The client's command text is never logged.
#
# Install:
#   sudo install -m 0755 deploy/backup-serve.sh /usr/local/sbin/wakebox-backup-serve

set -euo pipefail

export_dir=/var/backups/wakebox-export
cmd="${SSH_ORIGINAL_COMMAND:-}"
client="${SSH_CLIENT%% *}"
tag=wakebox-backup-offsite

if [[ "$cmd" =~ ^report-ok\ (wakebox-[0-9]{8}T[0-9]{6}Z\.db\.bak\.gz)$ ]]; then
    logger -t "$tag" "verified-copy file=${BASH_REMATCH[1]} from=$client"
    exit 0
fi

if [[ "$cmd" == "rsync --server --sender "* ]]; then
    logger -t "$tag" "pull from=$client"
    exec /usr/bin/rrsync -ro "$export_dir"
fi

logger -t "$tag" "rejected request from=$client"
echo "request not allowed" >&2
exit 1
