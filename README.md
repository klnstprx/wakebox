# WakeBox

Wake your computers from anywhere using your own ESP32 and a private web link.

Bring your own ESP32. The hosted relay is free and invite-only during the
pilot; payments and product accounts are not implemented. You can also run
your own relay, although the fresh self-hosted setup still needs end-to-end testing.

**Current status:** self-service relay enrollment, generic `esp32dev` firmware,
the protected setup portal, browser flashing, USB setup-details retrieval, and
access recovery are implemented. Automated relay tests and the firmware build
pass. Browser setup/enrollment and an off-LAN Linux PC wake have been confirmed
by the user; USB reconnect and Wi-Fi scanning were checked on development
boards. Physical recovery, Wi-Fi changes, and two-board isolation still need
verification before broader support claims or external onboarding.
The hosted deployment includes invite gating and a rate-limited access-request
form. Daily local backups and an isolated SQLite restore check pass; off-host
backups remain pending.

## Plan and documentation

- [Product decisions](docs/DESIGN.md) — scope, users, funding, and boundaries.
- [DIY release roadmap](docs/ROADMAP.md) — ordered phases and completion criteria.
- [Architecture](docs/ARCHITECTURE.md) — current behavior and planned transition.
- [Security](docs/SECURITY.md) — current protections and enrollment requirements.
- [Usage and deployment](docs/USAGE.md) — browser setup and operator reference.
- [Public release](docs/RELEASE.md) — release artifacts, verification, and publication steps.

The older `docs/SLICE*_PLAN.md` files preserve implementation history.
Use the roadmap for new work; historical status labels are not current status.

## Repository layout

| Directory | Purpose | Current state |
|---|---|---|
| [firmware](firmware/README.md) | PlatformIO / Arduino ESP32 firmware | Generic image, protected Wi-Fi portal, durable enrollment/recovery, HTTPS polling, WoL, LEDs, and BOOT setup |
| [relay](relay/README.md) | Go + SQLite + HTMX dashboard | Browser installer, enrollment/recovery, private dashboards, multi-target wake, limits, and operator administration |
| [site](site/README.md) | Former standalone landing page and waitlist | Inactive; the relay serves the current website |
| `deploy/` | Service, deployment, firewall, backup scripts | Live relay and daily local backup timer deployed |

An always-powered ESP32 must share the target's LAN broadcast domain.
The target needs WoL enabled. The dashboard reports ESP32 presence and relay
handoff, not confirmed target power status.

## Next milestone

Complete the physical verification matrix and publish verified CI artifacts,
then finish hosted operations before onboarding a small invited pilot. Existing factory-provisioned
development units must be reflashed and enrolled again; their old targets are
not transferred automatically.

WakeBox's own code is [MIT licensed](LICENSE). Bundled assets and dependencies
retain their [own licenses](THIRD_PARTY_NOTICES.md); firmware distribution has
[additional requirements](firmware/THIRD_PARTY_NOTICES.md).
