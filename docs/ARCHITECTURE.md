# Architecture

Updated: 2026-09-06.

```text
Setup browser ── HTTPS ──> enrollment API ──> SQLite
      │                                         ↑
      └── Web Serial ──> ESP32 ── HTTPS redeem/poll
                            │
                            └── UDP broadcast ──> target PC
```

The relay is one Go binary containing the JSON API, `/setup` browser installer,
firmware manifest/assets, and private-link dashboard. SQLite stores device,
dashboard, target, and temporary enrollment state. Wake commands remain in a
bounded in-memory queue and use the existing long-poll protocol.

## Enrollment

The browser creates independent 32-byte owner and setup secrets. `POST
/v1/enrollments` stores only their SHA-256 hashes. The copyable `WB1` setup code
contains the enrollment ID, setup secret, purpose, and current HTTPS origin; it
does not contain the owner secret.

Before redemption, firmware writes a pending versioned NVS record containing a
proposed device ID, polling token, recovery secret, enrollment data, and relay
origin. `POST /v1/enrollments/{id}/redeem` authenticates the setup secret and
atomically creates or recovers the device. Registration inserts an owner
bookmark whose hash is the owner-secret hash. Recovery verifies the device ID
and existing recovery secret, deletes every bookmark, rotates the polling token,
inserts the new owner bookmark, and leaves targets and the recovery secret in
place.

The completed enrollment stores credential fingerprints for 24 hours. An
identical retry returns the same device association; a different retry returns
409. Pending enrollments expire after 30 minutes. A firmware operation that can
no longer obtain a definite receipt re-enters physical recovery with its
proposed device ID and recovery secret intact.

## HTTP surface

| Method | Path | Purpose |
|---|---|---|
| `POST` | `/v1/enrollments` | Create `register` or `recover` enrollment |
| `GET` | `/v1/enrollments/{id}` | Owner-authenticated pending/completed status |
| `POST` | `/v1/enrollments/{id}/redeem` | Setup-secret-authenticated board redemption |
| `GET` | `/v1/poll` | Device bearer long-poll |
| `GET` | `/setup` | Browser installer and setup-details UI |
| `GET` | `/d/{secret}` | Owner dashboard |
| `POST` | `/d/{secret}/wake/{id}` | Wake a device-owned target |
| `POST`/`DELETE` | `/d/{secret}/targets...` | Manage targets |

Legacy `/v1/devices/claim` and `/v1/devices/pair` return HTTP 410 with
`re_enrollment_required`. Existing legacy rows remain in SQLite with credential
version 1, but bearer authentication accepts only version 2. Factory
provisioning is absent from the supported CLI.

## Local setup and recovery

A clean board opens a WPA2 setup network with a random password. The password
exists only for that setup session and is returned by the bounded
`WB_SETUP_INFO` serial command. It is never written to ordinary logs. The local
portal accepts mutations only for the AP IP Host and a random form token.

The portal validates the versioned setup code and HTTPS origin before writing a
pending NVS record. Wi-Fi updates touch only Wi-Fi keys. Holding BOOT for ten
seconds and releasing requests another setup session without clearing Wi-Fi,
device, recovery, or owner state. Setup closes after 30 minutes; enrolled boards
resume polling, while an unregistered board waits for another BOOT hold.

Active and pending NVS records use separate version commit markers. A response
loss or reboot cannot turn partially written proposed credentials into active
credentials. A normal USB reflash preserves NVS. Full erase removes recovery
credentials, so targets cannot be attached to the recreated device afterward.

## Limits and trust

Initial defaults are 100 active self-service devices, 100 pending enrollments,
1,000 completion receipts, five creations per IP per hour, one active poll per
device, 32 targets, and eight bookmarks. Enrollment creation is disabled unless
`WAKEBOX_ENROLLMENT_ENABLED=1`; recovery and accepted retries continue while it
is disabled. Cleanup runs every five minutes and transactionally before new
enrollment creation.

Firmware accepts only HTTPS relay origins whose certificate chains to the
embedded ISRG Root X1. Opening `/setup` on a self-hosted relay naturally places
that relay origin in the setup code, but a certificate under another root is
not supported by this firmware release.

ESP Web Tools 10.4.0 and its ESP32 chunks are hosted from the relay origin. The
installer has its own CSP allowance for component styles; scripts, manifests,
firmware, and serial handling remain local. The dashboard CSP stays unchanged.

## Wake semantics

The dashboard status describes the ESP32, not the target PC. A recently seen
device receives a short-lived in-memory command. HTTP 200 means a poll handler
dequeued it; HTTP 202 means handoff was not confirmed. Firmware sends three WoL
magic packets. Relay restart drops pending commands, and neither status proves
the PC booted.
