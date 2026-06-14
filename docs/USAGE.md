# WakeBox — Usage & Deployment

End-to-end guide for getting a WakeBox up and using it day-to-day.
Assumes Slice 2 (the version with SQLite + bookmark-URL auth + HTMX PWA).

For *why* the system is shaped this way, see `ARCHITECTURE.md`,
`SECURITY.md`, and `DESIGN.md`. This document is the operator's manual.

## What you get

- A small Go binary (`relay`) that runs an HTTP server with a SQLite
  database and a built-in PWA dashboard.
- An ESP32 firmware that long-polls the relay over HTTP and broadcasts
  Wake-on-LAN magic packets to MACs the relay tells it to wake.
- A bookmark URL per "user" — paste it once, treat it like a password,
  no signup or account.

Topology:

```
  [ Phone / browser ] ──HTTPS/HTTP──▶ [ Relay (Go + SQLite) ]
                                              ▲
                                              │ long-poll
                                              │
                                       [ ESP32 firmware ] ──UDP:9──▶ [ Target machine ]
                                          (on your LAN)
```

The ESP32 must share a broadcast domain with the machine you want to
wake. The relay can live anywhere both the ESP32 and the browser can
reach (laptop, home server, VPS).

## Prerequisites

- A 2.4 GHz Wi-Fi network the ESP32 can join.
- ESP32 dev board + USB cable.
- Target machine with Wake-on-LAN enabled in BIOS *and* in the OS NIC
  driver (Linux: `ethtool -s <iface> wol g`).
- Toolchain:
  - Go 1.26+ (for the relay).
  - PlatformIO Core (`pio`) for firmware builds.

## Quickstart (LAN, single laptop running everything)

This is the path verified end-to-end during Slice 2 manual testing.

### 1. Build and start the relay

```fish
cd relay
make build
./relay serve            # listens on :8080 by default
```

Or for development, `make run` / `go run ./cmd/relay serve`.

The SQLite database lives at `./wakebox.db` (override with
`WAKEBOX_DB`). Migrations run automatically on startup.

### 2. Provision an ESP32 device

In another terminal:

```fish
cd relay
./relay create-device --label "Living Room"
```

Output:

```
device_id: WB-eef0a9ef
token:     SCv8jXtbVt1n5MSsZFJiynihkbZFD6rnMi12FQ9ICVw
(record the token now — it is not stored in plaintext and cannot be recovered)
```

Copy `secrets.h.example` to `secrets.h` if you haven't already, then
edit `firmware/include/secrets.h`:

```c
#define WIFI_SSID       "your-wifi-ssid"
#define WIFI_PASSWORD   "your-wifi-password"
#define RELAY_URL       "http://<laptop-LAN-IP>:8080"
#define DEVICE_TOKEN    "SCv8jXtbVt1n5MSsZFJiynihkbZFD6rnMi12FQ9ICVw"
```

Find your LAN IP with:

```fish
ip -br addr show | rg -v 'lo|docker|virbr'
```

Flash the firmware:

```fish
cd firmware
pio run -t upload --upload-port /dev/ttyUSB0
```

The 921600 upload speed is finicky; if it fails mid-upload with "Unable
to verify flash chip connection," just re-run — it usually succeeds on
the second attempt. If it keeps failing, drop `upload_speed` in
`platformio.ini` to `460800` or `230400`.

Within ~10 seconds of boot, the ESP32 will start long-polling
`/v1/poll`. The relay logs each poll:

```
GET /v1/poll 204 25.023678455s
```

A 204 every ~25s means the auth handshake is working and there is no
command queued — this is the steady state.

### 3. Issue a bookmark URL

```fish
./relay create-bookmark \
  --device-id WB-eef0a9ef \
  --label "phone" \
  --base-url "http://<laptop-LAN-IP>:8080"
```

Output:

```
http://192.168.1.18:8080/d/SthSp9hCxwPHCpDdhbzsfrvrJMV-HEV1E4Bha7zYGQk
```

Send that URL to yourself however you like (signal, AirDrop, QR code).
**The URL itself is the credential** — anyone who has it can wake
anything attached to the device.

### 4. Use the PWA

Open the bookmark URL in any browser on the LAN. You'll see:

- An empty "Targets" list.
- An "Add a target" form (label + MAC).

Add a target — for example `Desktop`, `2C:F0:5D:A9:06:DC` — then tap
Wake. Watch the relay log:

```
POST /d/<redacted>/wake/1 202   <- PWA queued the command
GET  /v1/poll                200 4.9s   <- ESP picked it up early
```

The ESP then broadcasts the magic packet to `255.255.255.255:9` (or
the subnet broadcast); the target machine wakes within a few seconds.

You can verify without powering anything off by running tcpdump on the
LAN interface:

```fish
sudo tcpdump -i <iface> -nn -vv -X 'udp port 9 or udp port 7'
```

A correct magic packet is 102 bytes: `ff ff ff ff ff ff` followed by
the target MAC repeated 16 times. The WakeOnLan library sends it three
times by default for reliability against UDP loss.

## CLI reference

```
relay [subcommand] [flags]

subcommands:
  serve              run the HTTP relay (default)
  provision-device   issue per-unit factory secrets + a scannable setup QR (terminal preview + optional SVG label) for a new WakeBox (Slice 3+)
  create-device      issue a device with a raw device_token (testing / dev only)
  create-bookmark    issue a bookmark URL for an existing device (testing / dev only)
  delete-device      revoke a device (cascades to its bookmarks + targets)
  delete-bookmark    revoke a single bookmark URL

env:
  WAKEBOX_DB         SQLite path (default 'wakebox.db')
  WAKEBOX_BASE_URL   base URL for bookmark links + QR target (default 'http://localhost:8080')
```

`serve` flags: `-addr` (default `:8080`), `-tls-cert`, `-tls-key`.
`provision-device` flags: `-label`, `-base-url`, `--qr <path>`. Prints `device_id`, `factory_secret`, `pair_token`, the setup URL (`<base>/setup?id=<device_id>&pair=<pair_token>`), and the `env WAKEBOX_DEVICE_ID=… WAKEBOX_FACTORY_SECRET=… pio run -e factory -t upload` flash command (the secrets pass via environment variables that platformio.ini interpolates into C-string macros — `pio run` has no `-D` option). When attached to a terminal it also renders that setup URL as a scannable QR code preview on stderr for instant verification; pass `--qr <file.svg>` to additionally write a printable SVG QR label of the same URL (vector, so it prints crisply at any sticker size). The QR encodes **only** the setup URL (device_id + pair_token) and never the factory_secret. The factory_secret and pair_token are shown once and cannot be recovered.
`create-device` flags: `-label`. Hand-issues a `device_token` for a device that's flashed with `secrets.h` rather than going through `/v1/devices/pair`.
`create-bookmark` flags: `-device-id` (required), `-label`, `-base-url`. Hand-issues a bookmark URL without going through `/v1/devices/claim`.
`delete-device` flags: `-id` (required).
`delete-bookmark` flags: `-secret` (required, raw bookmark secret).

If `relay` is invoked with no subcommand, or with a flag-looking first
argument, it defaults to `serve` — so `relay -addr :9090` works.

## Revoking access

Two subcommands handle the common cases.

**Revoke a single bookmark URL** — paste the raw secret (the segment
after `/d/` in the URL):

```fish
./relay delete-bookmark --secret SthSp9hCxwPHCpDdhbzsfrvrJMV-HEV1E4Bha7zYGQk
```

The URL becomes 404 immediately on the next request.

**Revoke an entire device** — this cascades to every bookmark and every
target owned by the device:

```fish
./relay delete-device --id WB-eef0a9ef
```

The firmware's bearer token stops working — `/v1/poll` will return 401
and the ESP will sit in a retry loop until you flash a new token.

For the less common cases there's no CLI; drop to SQL:

```fish
sqlite3 wakebox.db
```

```sql
-- Revoke all bookmarks with a given label (labels aren't unique;
-- this could match more than one row).
DELETE FROM bookmarks WHERE label = 'phone';

-- Revoke every bookmark for one device but keep the device + firmware.
DELETE FROM bookmarks WHERE device_id = 'WB-eef0a9ef';
```

## Where to run the relay

### Laptop (development only)

Fine while you're working on it, but the relay needs to be running
whenever you want to wake something. The laptop has to stay on the
same Wi-Fi as the ESP32.

### Home server / Raspberry Pi (recommended)

Always-on, low power, on your LAN. The relay binary is statically
linked Go — copy it over, drop a systemd unit in place:

```ini
# /etc/systemd/system/wakebox-relay.service
[Unit]
Description=WakeBox relay
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=wakebox
Group=wakebox
WorkingDirectory=/var/lib/wakebox
Environment=WAKEBOX_DB=/var/lib/wakebox/wakebox.db
Environment=WAKEBOX_BASE_URL=http://wakebox.lan:8080
ExecStart=/usr/local/bin/relay serve -addr :8080
Restart=on-failure
RestartSec=5

# Hardening
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/wakebox

[Install]
WantedBy=multi-user.target
```

```fish
sudo useradd -r -s /usr/sbin/nologin -d /var/lib/wakebox wakebox
sudo install -d -o wakebox -g wakebox /var/lib/wakebox
sudo install -m 0755 relay/relay /usr/local/bin/relay
sudo install -m 0644 deploy/wakebox-relay.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now wakebox-relay
journalctl -u wakebox-relay -f
```

The shipped unit at `deploy/wakebox-relay.service` is the same template as
the one above, with production environment variables (`WAKEBOX_BASE_URL`,
`WAKEBOX_TRUST_CF_IP`) baked in. Edit it before `install` if your home
deployment needs different values.

Migrations apply on each start, so deploying a new version is just
"copy binary, `systemctl restart wakebox-relay`."

Back up `/var/lib/wakebox/wakebox.db` like any SQLite file — a `cp`
while idle is fine; for safety use `sqlite3 wakebox.db .backup`.

### VPS / public internet (production)

Deployed at `https://wakebox.tech` as of Slice 2.5. Reference layout:

| Layer | What | Notes |
|---|---|---|
| Host | Hetzner Cloud **CX23** in `nbg1` | Debian 13, 2 vCPU / 4 GB / 40 GB NVMe |
| Hardening | ufw, fail2ban, unattended-upgrades, key-only SSH, non-root admin user, root SSH disabled | ufw allows `:22` from anywhere, `:80/:443` from **Cloudflare edge ranges only** (see `deploy/cf-firewall.sh`) |
| DNS | Cloudflare zone, proxied (orange cloud) | A + AAAA at apex, CNAME for `www`. Origin IP never exposed in DNS |
| TLS edge | Cloudflare-issued public cert; mode **Full (strict)** | CF requires a valid origin cert before forwarding — protects against impersonation between CF and origin |
| TLS origin | Relay binds `:443` directly using a Cloudflare Origin CA cert at `/etc/ssl/wakebox/origin.{crt,key}` | No Caddy/nginx — single Go process. `AmbientCapabilities=CAP_NET_BIND_SERVICE` in the systemd unit lets the `wakebox` user bind <1024 |
| Edge rate limit | Cloudflare WAF rule on `/d/*` — 10 req/10s per IP, 10s block | Defense in depth on top of the app-layer per-IP unauth bucket from Phase C |
| Origin lockdown | `/etc/cron.weekly/wakebox-cf-firewall` (from `deploy/cf-firewall.sh`) | Auto-refreshes the ufw allow-list from `cloudflare.com/ips-v4` + `ips-v6` so a discovered origin IP cannot be probed directly |
| Deploy | `deploy/deploy.sh` from your laptop | Downloads the latest green CI artifact, `scp` + `systemctl restart` + healthz verify. Pass a run ID to roll back |
| Logs | journald | Structured zerolog JSON. Bookmark secrets redacted to `<redacted>` before logging |
| Backups | **deferred (E5)** | Will be Hetzner Storage Box via `deploy/backup.sh` + rclone — picked up when there's customer data worth backing up |

The ESP32 still has to live on the target machine's LAN. Moving the relay off-LAN doesn't move the magic packet, which has to originate inside the broadcast domain. The ESP polls outbound to `https://wakebox.tech` from inside your home network; TLS validation against the pinned ISRG Root X1 happens client-side on the device (see `firmware/src/main.cpp`).

Operational gotchas worth knowing:

- **`curl https://<origin-IP>` fails from outside CF**. That's the point — direct probing is blocked at the kernel. Always use the hostname. SSH on `:22` is unaffected (still reachable directly).
- **CF adds a new edge range between weekly refreshes** → traffic from that range gets dropped until the cron fires. Run `sudo /etc/cron.weekly/wakebox-cf-firewall` to refresh on demand.
- **The full provisioning runbook is in `docs/SLICE2.5_PLAN.md` §"Phase E"**. Reference it if rebuilding the VPS from scratch.

If you'd rather not run your own VPS, **Cloudflare Tunnel** or **Tailscale** are reasonable alternatives — they terminate TLS for you and the relay can stay plain HTTP behind the tunnel. The tradeoff is operating a tunnel daemon and tying the deployment to a vendor's control plane. The setup above (own VPS + CF in front) keeps the relay vendor-portable.

## Network requirements summary

| Hop | Protocol | Notes |
|---|---|---|
| Browser → relay | HTTP(S) | Whatever you expose. LAN HTTP is fine; public requires TLS. |
| ESP32 → relay | HTTP | Outbound from ESP, port matches `RELAY_URL`. Long-polls hold open for ~25s. |
| ESP32 → target | UDP/9 broadcast | Must share broadcast domain. VLANs / guest networks will silently drop this. |

## Operations

### Health checks

```
GET /healthz
```

Returns 200 with `{"status":"ok"}` when the DB is reachable, 503 with
`{"status":"down"}` otherwise. No auth required. Intended for load
balancers, Cloudflare origin checks, and uptime monitors (UptimeRobot,
Healthchecks.io). Sub-millisecond on a healthy host.

### Logs

Stderr. Request lines look like:

```
2026/05/21 17:04:41 POST /d/<redacted>/wake/1 202 206.259µs
2026/05/21 17:04:41 GET  /v1/poll              200 7.805949789s
```

Bookmark secrets are redacted by middleware before the path is
logged. Tokens are never logged in any form.

### Database

Single SQLite file. Three tables: `devices`, `bookmarks`, `targets`,
plus `schema_migrations`. Indexed for the queries we run. Safe to
inspect with `sqlite3` or any GUI tool.

### Updating

1. Pull / rebuild.
2. `systemctl restart wakebox-relay` (or just kill+restart).
3. Pending migrations apply automatically on startup.

The relay handles `SIGTERM` and `SIGINT` gracefully: in-flight requests
are notified via their request context (long-polls return a clean 204
within milliseconds), the HTTP server stops accepting new connections,
and SQLite is closed cleanly with the WAL checkpointed before exit. A
second Ctrl-C aborts hard if shutdown itself ever hangs.

Old firmware keeps working as long as the bearer token still resolves
to a device row.

### Re-keying a device

If a firmware token leaks (someone read your `secrets.h`, you flashed
the wrong board, etc.):

1. `./relay delete-device --id WB-…` — cascades to bookmarks and targets.
2. `./relay create-device --label "…"` — get a fresh token.
3. Update `secrets.h`, re-flash.
4. `./relay create-bookmark …` — issue fresh bookmark URLs to users.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| ESP32 never polls; no log entries | Wi-Fi join failed. Open the PlatformIO serial monitor (`pio device monitor -p /dev/ttyUSB0 -b 115200`). 2.4 GHz only. |
| `/v1/poll` returns 401 | `DEVICE_TOKEN` in `secrets.h` doesn't match any `devices.device_token_hash`. Re-create the device or copy the token verbatim and re-flash. |
| Bookmark URL returns 404 | Secret is wrong, or the bookmark row was deleted. Issue a new one. |
| Wake button does nothing (202 in log, target stays asleep) | Magic packet is fine but the target's NIC isn't honoring it. Check WoL is enabled in BIOS and OS. On Linux: `sudo ethtool <iface>` — look for `Wake-on: g`. |
| Magic packet visible in tcpdump on ESP's LAN but target doesn't wake | Some managed switches drop directed broadcast across VLANs. Put ESP and target in the same broadcast domain. |
| Upload to ESP fails at "Unable to verify flash chip connection" | Baud rate. Retry; if persistent, lower `upload_speed` in `platformio.ini`. |
| Relay restarts but loses data | Check `WAKEBOX_DB` — if it's relative and you started from a different cwd, you're hitting a different file. |

## Security posture (short version)

For the threat model and full reasoning see `SECURITY.md`. Short
version of what you need to remember:

- **Bookmark URLs are credentials.** Don't paste them in chats,
  screenshots, or issue trackers. Don't put them in URL shorteners.
- **Firmware tokens are in plaintext flash.** Anyone who can read the
  flash can impersonate the ESP32 to the relay. For a home device
  this is fine; if your threat model includes physical access by an
  attacker, this isn't ready.
- **The relay sees no PII.** No emails, no names, no IPs in the DB —
  just opaque IDs and hashes.
- **Until TLS lands, don't expose the relay to the open internet.**
  Use Tailscale or Cloudflare Tunnel as the interim.
