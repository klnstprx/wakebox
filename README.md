# WakeBox

Wake your computers from anywhere using an ESP32 and a private web link.

Live hosted pilot: <https://wakebox.tech> ([setup](https://wakebox.tech/setup), [docs](https://wakebox.tech/docs)).

Bring your own ESP32. The hosted relay is free and invite-only during the pilot; payments and product accounts are not implemented. You can also [run your own relay](docs/SELF-HOSTING.md) (its server setup is tested, though not yet together with a board).

**Current status:** the invite-only hosted pilot is live at `wakebox.tech`, and all physical board checks for `esp32dev` (browser flashing, USB pairing handoff, protected setup portal, off-LAN Linux PC wake, Wi-Fi changes, USB auto-recovery, power-loss interruption, settings-preserving updates, and two-board isolation) pass. Automated relay tests, `govulncheck`, and CI firmware relinking checks pass. Daily local SQLite backups are pulled nightly to an off-site NAS over Tailscale, and restore drills from both local and off-site copies passed.

## Get started

- [Quickstart](docs/QUICKSTART.md): flash the firmware, pair over USB, and wake a computer.
- [Preparing a computer for Wake-on-LAN](docs/WAKE-ON-LAN.md): BIOS/OS settings and finding the wired MAC address.
- [Self-hosting a relay](docs/SELF-HOSTING.md): run your own relay instead of the hosted one.

## Supported hardware

- **Tested board:** classic ESP32 development board with an ESP32-D0WD-V3 chip, 4 MB flash, and a CP210x USB-to-serial chip (PlatformIO `esp32dev`).
- **Experimental board:** ESP32-S3 (`esp32s3-cdc` for native USB-CDC and `esp32s3-uart` for USB-to-UART bridge boards, 4 MB DIO layout). Both compile and pass relinking checks in CI, though they have not yet been hardware-tested.
- **Other chips:** ESP32-S2 and C3 boards need a separate build.

### Other boards

If you get WakeBox running on another board (including ESP32-S3), or a different board fails in a way that looks fixable, please open an issue with the board name, chip revision and USB chip, the browser you used, and what worked. Pull requests that add a tested board configuration are welcome.

## Plan and documentation

- [Product decisions](docs/DESIGN.md): scope, users, funding, and boundaries.
- [DIY release roadmap](docs/ROADMAP.md): ordered phases and completion criteria.
- [Architecture](docs/ARCHITECTURE.md): current behavior and design.
- [Security](docs/SECURITY.md): current protections and enrollment requirements.
- [Usage and deployment](docs/USAGE.md): browser setup, verification record, and operator reference.
- [Public release](docs/RELEASE.md): release artifacts, verification, and publication steps.

The older `docs/SLICE*_PLAN.md` files preserve implementation history. Use the roadmap for new work; historical status labels are not current status.

## Repository layout

| Directory | Purpose | Current state |
|---|---|---|
| [firmware](firmware/README.md) | PlatformIO / Arduino ESP32 firmware | Multi-target (`esp32dev`, experimental `esp32s3-cdc`/`esp32s3-uart`), protected Wi-Fi portal, USB pairing handoff, durable enrollment/recovery, HTTPS polling, WoL, LEDs, and BOOT setup |
| [relay](relay/README.md) | Go + SQLite + HTMX dashboard | Browser installer, enrollment/recovery, private dashboards, multi-target wake, `/docs`, limits, and operator administration |
| `deploy/` | Service, deployment, firewall, backup scripts | Live relay, privacy notice, log retention, and daily backups deployed |

An always-powered ESP32 must share the target's LAN broadcast domain. The target needs Wake-on-LAN enabled. The dashboard reports ESP32 presence and relay handoff, not confirmed target power status.

## Next milestone

Collect external pilot feedback (including ESP32-S3 community reports), test self-hosting with a real Let's Encrypt certificate and board, and review monthly hosting costs against voluntary contributions.

WakeBox's own code is [MIT licensed](LICENSE). Bundled assets and dependencies retain their [own licenses](THIRD_PARTY_NOTICES.md); firmware distribution has [additional requirements](firmware/THIRD_PARTY_NOTICES.md).
