# wol_esp32 — WakeBox

A WoL-relay-on-a-stick: tiny ESP32-based device + cloud relay + PWA that lets
you wake your PC from anywhere with one tap.

Slice 1 complete: end-to-end pipe (curl → Go relay → ESP32 long-poll → magic
packet) is working on the local LAN. Being productized into a standalone
device + cloud relay + PWA; see `docs/` for the target design.

## Layout

```
.
├── docs/        System-level architecture, security, design docs
├── firmware/    ESP32 firmware (PlatformIO + Arduino C++)
├── relay/       Go server + HTMX-served PWA
├── site/        Standalone Go server for the wakebox.tech landing page + waitlist
└── README.md
```

Each component has its own README with build/run instructions:

- [firmware/README.md](firmware/README.md) — flashing the ESP32
- [relay/README.md](relay/README.md) — running the relay locally
- [site/README.md](site/README.md) — running the landing page locally

System-level docs:

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — components, data flows, schema
- [docs/SECURITY.md](docs/SECURITY.md) — threat model, mitigations, compliance
- [docs/DESIGN.md](docs/DESIGN.md) — product vision, personas, user journey

## Status

| Component | State |
|---|---|
| Firmware | Slice 1: HTTP long-poll to relay over LAN, Wi-Fi + WoL + LED state machine. No auth, no captive portal, no OTA — those are later slices. |
| Relay | Slice 1: in-memory queue, `POST /v1/wake` + `GET /v1/poll`, hardcoded device ID. Go + chi, ~7 tests including acceptance. No DB, no auth, no email. |
| PWA | Not started. Slice 2 — HTMX templates served by the relay. |
| Site | Landing page + launch waitlist (Stage 0 signal-check). Standalone Go server, strict CSP, self-hosted fonts, no trackers. Behind a front proxy on the apex; CI/deploy not yet wired. |

See `docs/ARCHITECTURE.md` "Open questions" section for outstanding decisions.
