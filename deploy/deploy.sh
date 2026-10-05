#!/usr/bin/env bash
# Pull a green CI build of the relay from GitHub Actions and ship it to the
# production VPS. Defaults to the latest successful run on main; pass a run
# ID to roll back to (or forward to) a specific historical build.
#
# Requirements on the laptop:
#   - gh CLI, authenticated (`gh auth status` should show a login)
#   - ssh alias `wakebox` configured in ~/.ssh/config
#   - curl
#   - python3
#
# Usage:
#   deploy/deploy.sh                # latest green test run on main
#   deploy/deploy.sh <run-id>       # specific run (for rollbacks)

set -euo pipefail

run_id="${1:-}"
if [[ -z "$run_id" ]]; then
    run_id=$(gh run list \
        --workflow=test.yml --branch=main --status=success \
        --limit=1 --json databaseId --jq '.[0].databaseId')
    if [[ -z "$run_id" ]]; then
        echo "no successful test runs found on main" >&2
        exit 1
    fi
fi

echo "==> deploying run $run_id"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

gh run download "$run_id" --name relay-linux-amd64 --dir "$tmp"
binary="$tmp/relay"
python3 - "$tmp" <<'PY'
import hashlib
import pathlib
import shutil
import sys
import tarfile

directory = pathlib.Path(sys.argv[1])
archives = list(directory.glob("wakebox-*-linux-amd64.tar.gz"))
if len(archives) != 1:
    raise SystemExit("expected exactly one Linux amd64 release archive")
archive = archives[0]
checksums = dict(line.split("  ", 1)[::-1] for line in (directory / "SHA256SUMS").read_text().splitlines())
if checksums.get(archive.name) != hashlib.sha256(archive.read_bytes()).hexdigest():
    raise SystemExit("release archive checksum mismatch")
with tarfile.open(archive) as bundle:
    member = bundle.getmember(archive.name[:-7] + "/relay")
    if not member.isfile():
        raise SystemExit("release binary is not a regular file")
    with bundle.extractfile(member) as source, (directory / "relay").open("wb") as destination:
        shutil.copyfileobj(source, destination)
(directory / "relay").chmod(0o755)
print("==> verified release archive: " + archive.name)
PY

read -rp "deploy to wakebox.tech? [y/N] " yn
[[ "$yn" =~ ^[Yy] ]] || { echo "aborted"; exit 1; }

scp "$binary" wakebox:/tmp/relay-new

# Atomic install + restart, then verify the unit didn't crash on the new binary.
ssh wakebox '
    set -euo pipefail
    sudo systemctl start wakebox-backup.service
    sudo install -m 0755 -o root -g root /tmp/relay-new /usr/local/bin/relay
    rm /tmp/relay-new
    sudo systemctl restart wakebox-relay
    sleep 2
    sudo systemctl is-active wakebox-relay > /dev/null \
        || { sudo journalctl -u wakebox-relay -n 30 --no-pager; exit 1; }
'

# End-to-end healthcheck through Cloudflare. If this fails, the unit started
# but something downstream broke (cert perms, port binding, etc.) — investigate.
echo "==> verifying healthz via Cloudflare..."
if curl -sf -o /dev/null -m 10 https://wakebox.tech/healthz; then
    echo "OK — deployed run $run_id"
else
    echo "FAIL: /healthz did not return 200 within 10s — investigate now" >&2
    exit 1
fi
