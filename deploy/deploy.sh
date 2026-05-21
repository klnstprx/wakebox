#!/usr/bin/env bash
# Pull a green CI build of the relay from GitHub Actions and ship it to the
# production VPS. Defaults to the latest successful run on main; pass a run
# ID to roll back to (or forward to) a specific historical build.
#
# Requirements on the laptop:
#   - gh CLI, authenticated (`gh auth status` should show a login)
#   - ssh alias `wakebox` configured in ~/.ssh/config
#   - curl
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
binary="$tmp/relay-linux-amd64"
if [[ ! -f "$binary" ]]; then
    echo "artifact downloaded but relay-linux-amd64 not found in $tmp" >&2
    exit 1
fi

sha=$(sha256sum "$binary" | awk '{print $1}')
size=$(stat -c '%s' "$binary")
echo "==> binary: ${size} bytes, sha256=${sha:0:16}..."

read -rp "deploy to wakebox.tech? [y/N] " yn
[[ "$yn" =~ ^[Yy] ]] || { echo "aborted"; exit 1; }

scp "$binary" wakebox:/tmp/relay-new

# Atomic install + restart, then verify the unit didn't crash on the new binary.
ssh wakebox '
    set -euo pipefail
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
