#!/usr/bin/env bash
# Pull WakeBox relay backups from the VPS to the home NAS over Tailscale.
# Runs on the NAS as an unprivileged user from cron. The NAS pulls (the VPS
# cannot reach or delete these copies), verifies the newest archive is an
# intact SQLite database, keeps KEEP_DAYS of history, and reports success to
# the VPS so the dashboard can flag a stale off-site copy.
#
# One-time setup on the NAS (as the backup user):
#   ssh-keygen -t ed25519 -N '' -C wakebox-backup-pull -f ~/.ssh/wakebox_backup_ed25519
#   # pin the VPS host key, verified out of band:
#   echo "<VPS tailnet IP> ssh-ed25519 AAAA..." > ~/.ssh/known_hosts_wakebox_backup
#   install -D -m 0755 nas-backup-pull.sh ~/.local/bin/wakebox-backup-pull
#   crontab: 30 4 * * * WAKEBOX_VPS=<VPS tailnet IP> $HOME/.local/bin/wakebox-backup-pull >> $HOME/.local/state/wakebox-backup-pull.log 2>&1
#
# The VPS side is deploy/backup-serve.sh (forced command for user wbpull).
#
# Environment (all optional):
#   WAKEBOX_VPS            VPS tailnet address        (required)
#   WAKEBOX_PULL_DEST      local backup directory     (default ~/backups/wakebox)
#   WAKEBOX_KEEP_DAYS      local retention in days    (default 30; backups keep
#                          deleted device records, so this bounds deletion delay)
#   WAKEBOX_MAX_AGE_HOURS  newest archive must be younger than this (default 36)

set -euo pipefail

vps="${WAKEBOX_VPS:?set WAKEBOX_VPS to the VPS tailnet address}"
dest="${WAKEBOX_PULL_DEST:-$HOME/backups/wakebox}"
keep_days="${WAKEBOX_KEEP_DAYS:-30}"
max_age_hours="${WAKEBOX_MAX_AGE_HOURS:-36}"
key="$HOME/.ssh/wakebox_backup_ed25519"
known_hosts="$HOME/.ssh/known_hosts_wakebox_backup"

log() { echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*"; }
fail() { log "FAIL: $*"; exit 1; }

umask 077
mkdir -p "$dest"
ssh_cmd=(ssh -i "$key" -o IdentitiesOnly=yes -o BatchMode=yes -o ConnectTimeout=30
    -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$known_hosts")

# Archives are immutable, so a plain copy of anything new is enough; no
# --delete, so local history outlives the VPS's 7-day retention.
rsync -rt --include='wakebox-*.db.bak.gz' --exclude='*' \
    -e "${ssh_cmd[*]}" "wbpull@$vps:/" "$dest/" \
    || fail "rsync from $vps failed"

newest=$(find "$dest" -maxdepth 1 -name 'wakebox-*.db.bak.gz' -printf '%f\n' | sort | tail -n 1)
[[ -n "$newest" ]] || fail "no archives in $dest"

# Name carries the backup time: wakebox-YYYYMMDDTHHMMSSZ.db.bak.gz
stamp="${newest#wakebox-}"; stamp="${stamp%%Z*}"
backup_epoch=$(date -u -d "${stamp:0:8} ${stamp:9:2}:${stamp:11:2}:${stamp:13:2}" +%s) \
    || fail "cannot parse timestamp in $newest"
age_hours=$(( ($(date -u +%s) - backup_epoch) / 3600 ))
(( age_hours < max_age_hours )) \
    || fail "newest archive $newest is ${age_hours}h old; is the VPS backup timer running?"

gzip -t "$dest/$newest" || fail "$newest is not a valid gzip file"
python3 -I - "$dest/$newest" <<'PY' || fail "$newest failed the SQLite integrity check"
import gzip, os, shutil, sqlite3, sys, tempfile
fd, path = tempfile.mkstemp(suffix=".db")
try:
    with os.fdopen(fd, "wb") as out, gzip.open(sys.argv[1], "rb") as src:
        shutil.copyfileobj(src, out)
    db = sqlite3.connect(f"file:{path}?mode=ro", uri=True)
    result = db.execute("PRAGMA integrity_check").fetchone()[0]
    db.close()
    sys.exit(0 if result == "ok" else 1)
finally:
    os.unlink(path)
PY

"${ssh_cmd[@]}" "wbpull@$vps" "report-ok $newest" || log "warning: could not report success to VPS"

find "$dest" -maxdepth 1 -name 'wakebox-*.db.bak.gz' -type f -mtime "+$keep_days" -delete

count=$(find "$dest" -maxdepth 1 -name 'wakebox-*.db.bak.gz' | wc -l)
log "OK: newest $newest (${age_hours}h old) verified; $count archives in $dest"
