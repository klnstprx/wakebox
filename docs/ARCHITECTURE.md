# Architecture

> **Note**: this describes the target architecture for the productized WakeBox.
> The code currently in this repo is a Telegram-based prototype that proved
> the firmware fundamentals (Wi-Fi, WoL, polling pattern). Productization
> swaps Telegram for a custom relay + PWA.

## Overview

WakeBox is a three-component system:

1. **Device** — small ESP32-based box on the user's home LAN
2. **Relay** — stateless HTTP service in the cloud
3. **PWA** — phone app loaded from a static URL

The device sits behind home NAT and can't be reached from the internet. The
PWA needs to wake the desktop from anywhere. The relay bridges them: device
long-polls the relay; PWA POSTs commands to the relay; relay hands the command
to the waiting device.

## System diagram

```
   ┌──────────┐                ┌──────────────┐                ┌─────────────────┐
   │  Phone   │                │              │                │  Home LAN       │
   │   PWA    │   POST /wake   │    Relay     │   /poll (held) │  ┌───────────┐  │
   │          │ ────────────►  │   (HTTPS)    │  ◄──────────── │  │  WakeBox   │  │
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

- Connects to home Wi-Fi (creds from NVS)
- Long-polls relay over HTTPS (25s server-side timeout)
- On wake command: sends WoL magic packet (UDP/9 broadcast) to configured target MAC(s)
- LED state machine on FreeRTOS task pinned to core 0 (independent of network blocking)
- NVS storage for all state (no SD card)
- OTA: pulls signed firmware binary on command, ECDSA-verifies before installing

PlatformIO + Arduino framework. Single binary, ~1 MB flash.

### Relay server (Go)

Stateless HTTP API in front of SQLite (Postgres at scale). Runs on a 5€/month
VPS, Cloudflare in front for TLS termination and DDoS protection.

Endpoints:

| Method | Path | Auth | Purpose |
|---|---|---|---|
| POST | `/v1/auth/login` | — | Send magic-link email |
| GET | `/v1/auth/verify` | — | Validate token, create session, redirect |
| POST | `/v1/auth/logout` | session | Clear session |
| POST | `/v1/devices/claim` | session | PWA claims device by ID after QR scan |
| POST | `/v1/devices/pair` | factory HMAC | Device exchanges secret for bearer token |
| GET | `/v1/poll` | bearer | Device long-polls for commands |
| POST | `/v1/poll/ack` | bearer | Device confirms command executed |
| POST | `/v1/wake` | session | PWA sends wake command |
| GET | `/v1/devices` | session | PWA lists user's devices |
| GET | `/v1/firmware/latest` | bearer | Device checks for updates |
| GET | `/v1/firmware/<ver>.bin` | bearer | Device downloads firmware |

Stack defaults: Go + chi router + modernc.org/sqlite + zerolog (matches user's preferences).

### PWA

Static SPA. Hosted on Cloudflare Pages (free tier). No backend of its own —
talks only to the relay.

Key pages:

- Login / register
- Device list (one card per claimed WakeBox, with online status)
- Wake screen per device (one button per configured target)
- Add device (QR scanner → claim flow → Wi-Fi setup walkthrough)
- Settings (rename, manage targets, trigger OTA, factory reset)

Framework: TBD. HTMX is on the table given backend preferences, but a small
SPA (Preact, Svelte) may fit better for an installable PWA.

## Data flows

### Provisioning (first-time setup)

```
1. User unboxes, plugs in
2. Device boots in AP mode → SSID "WakeBox-7F3A92"
3. User scans QR on label → wakebox.io/setup?id=WB-7F3A92
4. PWA: signup/login if needed
5. PWA POST /v1/devices/claim {device_id}
   → server marks device as owned-by-user
6. PWA prompts user to join WakeBox-7F3A92 Wi-Fi network
7. Phone joins ESP's AP; captive portal at 192.168.4.1 opens
8. Captive portal form: home SSID + password + target MAC(s)
9. ESP saves to NVS, switches to STA mode, joins home Wi-Fi
10. ESP POST /v1/devices/pair {device_id, hmac=HMAC(secret, ts+device_id), ts}
    → server verifies HMAC, returns bearer_token
11. ESP stores bearer_token, starts long-polling /v1/poll
12. PWA detects device online; user sees green status + wake button
```

### Wake flow (daily use)

```
1. User taps "Wake desktop" in PWA
2. PWA POST /v1/wake {device_id, target: "desktop"}  (auth: session)
3. Relay validates ownership, queues command
4. Device's open /v1/poll request returns: {cmd: "wake", target_mac: "..."}
5. Device sends 3× UDP broadcast magic packet
6. Device POST /v1/poll/ack {command_id}
7. PWA shows "Wake sent" within ~1-2s
```

Latency: ~100ms phone→relay + ~50ms relay→device + ~100ms WoL on LAN ≈ 250ms
to wake_initiated. Desktop POST then takes 10-30s to actually boot — that's
out of our control.

### OTA update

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
| `device_secret` | bytes (32) | Factory |
| `wifi_ssid` | string | User (captive portal) |
| `wifi_pass` | string | User (captive portal) |
| `targets` | JSON array | User (captive portal or PWA), `[{label, mac}, ...]` |
| `bearer_token` | string | Relay (after pair) |
| `relay_url` | string | Default `https://relay.wakebox.io`, configurable for self-hosters |
| `fw_version` | string | Build-time constant |

### Relay DB schema (sketch)

- `users(id, email, created_at, last_login)`
- `magic_link_tokens(token_hash, user_id, expires_at, used_at)`
- `sessions(id, user_id, expires_at, last_used_at)`
- `devices(id, owner_user_id, factory_secret_hash, bearer_token_hash, last_seen, fw_version)`
- `targets(id, device_id, label, mac)`
- `commands(id, device_id, payload, created_at, delivered_at, acked_at)`
- `firmware_versions(version, signature, sha256, released_at)`

## Open questions

- **Multi-user devices**: spouse wants to wake the same PC. Defer to v2 (sharing model needed).
- **Self-hosted relay**: support `relay_url` config so power users can run their own. Document a `docker-compose.yml` for the relay. Low effort, big credibility.
- **Telemetry**: none in v1. Relay logs are minimal (no IP, no MAC, no wake patterns past 7 days). Keeps the privacy story clean.
- **Account-less mode**: PWA login adds friction. Could v1.5 support a "device + paired phone" mode without an account, using the phone's local keypair? Maybe — defer until first beta feedback.
- **PWA framework**: HTMX vs small SPA. HTMX matches backend preferences but PWA install / offline behavior is awkward. Likely Svelte/Preact for the app, HTMX for the marketing site.
