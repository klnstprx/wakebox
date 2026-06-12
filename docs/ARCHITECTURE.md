# Architecture

> **Note**: this describes the target architecture for the productized WakeBox.
> Slice 1 is complete: ESP32 firmware long-polls a Go relay over HTTP, no auth
> yet. Slice 2 adds SQLite + bookmark-URL auth + an HTMX PWA. See
> `SLICE1_PLAN.md` and `SLICE2_PLAN.md` for the build progression.

## Overview

WakeBox is a three-component system:

1. **Device** — small ESP32-based box on the user's home LAN
2. **Relay** — stateless HTTP service in the cloud
3. **PWA** — phone web app served by the relay

The device sits behind home NAT and can't be reached from the internet. The
PWA needs to wake the desktop from anywhere. The relay bridges them: device
long-polls the relay; PWA POSTs commands to the relay; relay hands the command
to the waiting device.

## Auth model: bookmark URLs, no accounts

WakeBox does not use email signups, passwords, or user accounts. Instead:

- Each WakeBox issues **bookmark URLs** like `wakebox.tech/d/<32-byte-secret>`.
- A bookmark URL *is* the credential. Possession = access.
- User pairs their phone by scanning the device's QR code; the PWA exchanges
  the pairing token for a bookmark URL; user bookmarks it / adds to home
  screen.
- Lost phone or shared URL? Reset the device (10s button hold) — all
  existing bookmarks are invalidated; user re-pairs to get a fresh one.
- Sharing with family = sharing the URL, or generating additional bookmarks
  per family member (each independently revocable).

Why not email-based auth: privacy (relay never sees PII), simpler
implementation, fewer attack surfaces, and a real product differentiator vs
every smart-home device that demands your email. See `SECURITY.md` for the
threat model.

## System diagram

```
   ┌──────────┐                ┌──────────────┐                ┌─────────────────┐
   │  Phone   │                │              │                │  Home LAN       │
   │   PWA    │   POST /wake   │    Relay     │   /poll (held) │  ┌───────────┐  │
   │ /d/<sec> │ ────────────►  │   (HTTPS)    │  ◄──────────── │  │  WakeBox  │  │
   │          │   200 OK       │              │   200 (cmd)    │  │  (ESP32)  │  │
   │          │ ◄────────────  │              │  ────────────► │  │           │  │
   └──────────┘                └──────────────┘                │  └─────┬─────┘  │
                                                               │        │ UDP/9  │
                                                               │        │ broad. │
                                                               │  ┌─────▼─────┐  │
                                                               │  │  Desktop  │  │
                                                               │  └───────────┘  │
                                                               └─────────────────┘
```

## Components

### Device firmware (ESP32, Arduino C++)

- Connects to home Wi-Fi (creds from NVS — Slice 3+ adds captive portal)
- Long-polls relay (Slice 1: HTTP plain text. Slice 2+: with `Authorization: Bearer <device_token>` header)
- On wake command: sends WoL magic packet (UDP/9 broadcast) to target MAC
- LED state machine on a FreeRTOS task pinned to core 0 (independent of network blocking)
- NVS storage for `wifi_ssid`, `wifi_password`, `relay_url`, `device_token`, `fw_version`
- OTA: pulls signed firmware binary on command, ECDSA-verifies before installing (Slice 4+)

PlatformIO + Arduino framework. Single binary, ~1 MB flash.

### Relay server (Go)

HTTP API in front of SQLite (single binary, no separate DB server). Runs on
a 5€/month VPS, Cloudflare in front for TLS termination and DDoS protection.

Endpoints:

| Method | Path | Auth | Purpose |
|---|---|---|---|
| GET  | `/v1/poll` | bearer (device_token) | Device long-polls for commands |
| POST | `/v1/poll/ack` | bearer (device_token) | Device confirms command executed |
| GET  | `/d/<secret>` | bookmark URL | PWA device dashboard (HTMX) |
| POST | `/d/<secret>/wake` | bookmark URL | PWA sends wake command for a target |
| POST | `/d/<secret>/targets` | bookmark URL | Add a wake target (MAC + label) |
| DELETE | `/d/<secret>/targets/<id>` | bookmark URL | Remove a target |
| POST | `/v1/devices/pair` | factory HMAC | Device exchanges factory secret → device_token (Slice 3+) |
| POST | `/v1/devices/claim` | pairing token | PWA claims an unpaired device → bookmark URL (Slice 3+) |
| GET  | `/v1/firmware/latest` | bearer | Device checks for updates (Slice 4+) |
| GET  | `/v1/firmware/<ver>.bin` | bearer | Device downloads firmware (Slice 4+) |

Stack: Go + chi router + modernc.org/sqlite + stdlib `html/template` (matches
guidelines in `GUIDELINES.md`).

### PWA

Server-rendered HTML served by the relay (no separate hosting, no SPA build
pipeline). HTMX provides interactivity. Loaded by visiting the bookmark URL.

Key pages (Slice 2+):

- `/d/<secret>` — dashboard: device label, status, list of targets with
  Wake button + delete per target, "add target" form
- `/d/<secret>` settings section (HTMX-swapped) — rename targets, generate
  additional bookmark URLs for sharing (Slice 2.5+)

Manifest + service worker for "Add to home screen" — deferred to a later
slice. Until then, browser bookmark works fine.

## Data flows

### Provisioning (first-time setup, Slice 3+)

```
1. User unboxes WakeBox, plugs in
2. Device boots in AP mode → SSID "WakeBox-7f3a92c1"
3. User scans QR on label → wakebox.tech/setup?id=WB-7f3a92c1&pair=<one-shot-token>
4. PWA POST /v1/devices/claim {device_id, pair_token}
   → relay validates pair_token, marks claimed_at, creates a bookmark URL, returns it
5. PWA prompts user to join WakeBox-7f3a92c1 Wi-Fi network
6. Phone joins ESP's AP; captive portal at 192.168.4.1 opens
7. Captive portal form: home SSID + password
8. ESP saves to NVS, switches to STA mode, joins home Wi-Fi
9. ESP POST /v1/devices/pair {device_id, ts, hmac}
   where hmac = HMAC-SHA256(factory_secret, "v1\n" + device_id + "\n" + ts), base64url-encoded
   → relay verifies HMAC against the stored factory_secret, checks ts is within
     [server_now - 300, server_now + 30] seconds and > last_pair_ts, returns device_token
10. ESP stores device_token, starts long-polling /v1/poll
11. PWA shows the bookmark URL — user adds to home screen
12. Done. User opens bookmark URL → sees dashboard → can wake
```

Slice 1 and 2 short-circuit this: device + bookmark + targets are seeded via
the `relay create-device` and `relay create-bookmark` CLI subcommands, then
the device_token is hardcoded into `firmware/include/secrets.h`.

### Wake flow (daily use)

```
1. User opens bookmark URL on phone → /d/<secret>
2. PWA renders dashboard with N targets (one button each)
3. User taps "Wake desktop" → PWA POST /d/<secret>/wake target_id=N (HTMX)
4. Relay resolves bookmark → device → queues command on the per-device channel
5. Device's open /v1/poll request returns: {target: "AA:BB:..."}
6. Device sends 3× UDP broadcast magic packet
7. Device POST /v1/poll/ack {command_id}
8. PWA updates the row to show "wake sent" (HTMX swap)
```

Latency: ~100ms phone→relay + ~50ms relay→device + ~100ms WoL on LAN ≈ 250ms
to wake_initiated. Desktop then takes 10-30s to actually POST — out of our
control.

### OTA update (Slice 4+)

```
1. Device on boot (or daily) calls GET /v1/firmware/latest
2. If newer version available: GET /v1/firmware/<ver>.bin (signed)
3. ESP verifies ECDSA signature against built-in public key
4. ESP writes to inactive OTA partition, marks active, reboots
5. New firmware confirms success via Update.commit() after Wi-Fi connect
6. If new firmware fails to commit (crash on boot), bootloader rolls back
```

## Storage

### Device NVS

| Key | Type | Source |
|---|---|---|
| `device_id` | string (8) | Factory (also on QR label) |
| `factory_secret` | bytes (32) | Factory, used to authenticate first pair |
| `device_token` | string | Relay (returned by `/v1/devices/pair`) |
| `wifi_ssid` | string | User (captive portal) |
| `wifi_pass` | string | User (captive portal) |
| `relay_url` | string | Default `https://wakebox.tech`, configurable for self-hosters |
| `fw_version` | string | Build-time constant |

### Relay DB schema (Slice 2)

```sql
CREATE TABLE devices (
    id                  TEXT PRIMARY KEY,         -- "WB-7f3a92c1"
    factory_secret      TEXT,                     -- base64url, NULL until Slice 3 provisioning; plaintext (see SECURITY.md)
    pair_token_hash     TEXT,                     -- one-shot QR token, NULL until provisioned, then permanent (re-claim after reset reuses it)
    device_token_hash   TEXT NOT NULL UNIQUE,     -- firmware auth; provisioned-but-unpaired rows hold the 'unpaired:<device_id>' sentinel (a sha256-hex hash can never collide with it)
    label               TEXT,
    created_at          DATETIME NOT NULL,
    last_seen           DATETIME,
    claimed_at          DATETIME,                 -- set by /v1/devices/claim; NULL'd by re-pair
    paired_at           DATETIME,                 -- set by /v1/devices/pair (first success)
    last_pair_ts        INTEGER                   -- unix seconds; monotonic guard against pair replay
);

CREATE TABLE bookmarks (
    secret_hash         TEXT PRIMARY KEY,         -- PWA auth
    device_id           TEXT NOT NULL REFERENCES devices(id),
    label               TEXT,
    created_at          DATETIME NOT NULL,
    last_used_at        DATETIME
);

CREATE TABLE targets (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id           TEXT NOT NULL REFERENCES devices(id),
    label               TEXT NOT NULL,
    mac                 TEXT NOT NULL,
    created_at          DATETIME NOT NULL
);
```

Notable absence: no `users` table, no `sessions`, no `magic_link_tokens`.
Privacy follows from this: the relay literally cannot link a wake event to
a person, only to a device + bookmark.

### Slice 4+ additions

- `commands(id, device_id, payload, created_at, delivered_at, acked_at)` — durability for commands across server restarts (Slice 1-2 use an in-memory queue)
- `firmware_versions(version, signature, sha256, released_at)` — signed OTA metadata

## Open questions

- **Multi-bookmark UI**: Slice 2 issues one bookmark per device. UI to generate / revoke additional bookmarks (for family sharing) lands in Slice 2.5 or 3.
- **Self-hosted relay**: support `relay_url` config on the device. Document a `docker-compose.yml`. Cheap to do, big credibility.
- **Telemetry**: none. Relay logs the minimum to operate (no IP past 24h, no wake patterns past 7d).
- **Bookmark URL format**: 32 random bytes → 43-char base64url. Could shorten if aesthetics matter; doesn't right now.
