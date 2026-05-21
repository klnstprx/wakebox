#!/usr/bin/env bash
# Refresh ufw rules so :80 and :443 only accept connections from Cloudflare's
# edge ranges. Idempotent — safe for initial setup and periodic refresh.
#
# Why: with Cloudflare in front of wakebox.tech, the origin IP gets discovered
# via Censys / DNS history / certificate transparency. Any scanner can then
# hit 204.168.254.9:443 directly, bypassing CF's edge rate-limiting (E6).
# Locking :80/:443 to CF ranges closes the bypass — direct probes drop at the
# kernel before reaching the relay's TLS handshake.
#
# Install:
#   sudo install -m 0755 deploy/cf-firewall.sh /etc/cron.weekly/wakebox-cf-firewall
#   sudo /etc/cron.weekly/wakebox-cf-firewall   # one-shot for initial setup
#
# Caveats:
#   - SSH on :22 is unaffected (different ufw rules)
#   - You can no longer curl wakebox.tech via the origin IP from outside CF.
#     That's the point. Always use the hostname.
#   - If CF adds a new range between weekly runs, traffic from that range is
#     temporarily refused. Run this manually to recover faster than waiting.

set -euo pipefail

CF_MARKER='cf-edge-allow'
CF_V4_URL='https://www.cloudflare.com/ips-v4'
CF_V6_URL='https://www.cloudflare.com/ips-v6'

if [[ $EUID -ne 0 ]]; then
    echo "must run as root" >&2
    exit 1
fi

# Fetch fresh ranges. Refuse to proceed on empty result — better to leave
# stale rules in place than open the firewall to the world via a cleared list.
cidrs=$(curl -fsS --max-time 10 "$CF_V4_URL")$'\n'$(curl -fsS --max-time 10 "$CF_V6_URL")
if [[ -z "${cidrs//[[:space:]]/}" ]]; then
    echo "fetched empty CF IP list, refusing to apply" >&2
    exit 1
fi

# Add fresh rules FIRST so there's no window where :443 is closed.
echo "==> adding fresh CF allow rules for :80 and :443..."
while IFS= read -r cidr; do
    [[ -z "$cidr" ]] && continue
    ufw allow proto tcp from "$cidr" to any port 80,443 comment "$CF_MARKER" > /dev/null
done <<< "$cidrs"

# Remove stale CF-tagged rules (ranges that may have been retired by CF).
# Walk numbered status in reverse so deletions don't shift indices we still
# need. Match only rules carrying our marker comment so we never touch
# unrelated rules (ssh, app-layer, etc.).
echo "==> removing stale $CF_MARKER rules..."
mapfile -t stale_numbers < <(
    ufw status numbered \
        | grep -E "\[\s*[0-9]+\].*$CF_MARKER" \
        | sed -E 's/^\[\s*([0-9]+)\].*/\1/' \
        | sort -rn
)
# Only delete duplicates of rules we just added (any extras beyond the fresh
# set are stale). We do this by comparing against the freshly-added CIDRs —
# but the simpler invariant: ufw allow is set-based for identical specs, so
# adding the same rule twice doesn't duplicate. Stale rules are ones whose
# CIDR no longer appears in $cidrs.
for n in "${stale_numbers[@]}"; do
    rule_line=$(ufw status numbered | grep -E "^\[\s*$n\]" || true)
    # Extract the CIDR from the "from <cidr>" portion of the rule line.
    rule_cidr=$(echo "$rule_line" | grep -oE '([0-9a-fA-F.:]+/[0-9]+)' | head -1)
    if [[ -n "$rule_cidr" ]] && ! grep -qxF "$rule_cidr" <<< "$cidrs"; then
        ufw --force delete "$n" > /dev/null
        echo "    deleted stale rule for $rule_cidr"
    fi
done

# On first run, the broad allow-from-anywhere :80/:443 rules from initial
# setup are still in place. Remove them so origin-IP probes actually drop.
# Subsequent runs: these are already gone, the deletes become no-ops.
ufw --force delete allow 80/tcp 2>/dev/null || true
ufw --force delete allow 443/tcp 2>/dev/null || true

echo "==> done."
