# DIY release roadmap

Updated: 2026-12-16. Status: invite-only hosted pilot is deployed on 0.5.0; all
listed board checks (USB pairing, off-LAN wake, Wi-Fi change, USB auto-recovery,
power-loss interruption, settings-preserving USB update, and two-board isolation)
are verified on ESP32-D0WD-V3 / CP2102. Ready for external pilot invites.

This is the active roadmap. [DESIGN.md](DESIGN.md) defines product decisions;
[ARCHITECTURE.md](ARCHITECTURE.md) records current behavior and the transition.
Older `SLICE*_PLAN.md` files are historical implementation records.

## Objective and baseline

Let someone bring a supported ESP32, install published firmware, enroll without
operator assistance, and wake a computer using a private link. Offer hosted
relay access and a tested self-hosted path. Aim to cover recurring service costs
through voluntary contributions initially.

The relay, generic firmware, protected captive portal, browser installer,
self-service enrollment, access recovery, dashboard, invite-only registration,
contact form, and bounded resource model are implemented. The hosted relay is
deployed with registration gated by single-use invites. Current physical and
browser evidence is recorded in [USAGE.md](USAGE.md); untested cases remain
explicitly marked there.

## Phase 1 — Self-service enrollment

Status: implemented and covered by automated relay acceptance tests.

- [x] Specify browser/device enrollment, local credential transfer, atomic
  redemption, secret lifetimes, and retry semantics.
- [x] Define lost-link recovery, Wi-Fi reset, device deletion, and relay
  migration, including when old tokens and bookmarks are revoked.
- [x] Retain legacy database rows but require existing factory boards to be
  reflashed and re-enrolled; old targets are not transferred.
- [x] Implement registration and credential persistence without per-device
  compilation or shared secrets in distributed firmware.
- [x] Add expiring registrations, IP/global enrollment bounds, device/storage
  and concurrent-poll limits, and an enrollment-disable switch.
- [x] Test successful enrollment-to-dashboard/poll, wrong/expired/reused credentials,
  competing claims, interrupted requests, resource limits, recovery, and
  existing-device compatibility through observable behavior.

**Done when:** two fresh devices enroll independently with isolated owner
dashboards and no operator DB access; a third party cannot claim them using
only an ID. Recovery and retries have explicit, tested outcomes.

## Phase 2 — ESP32 installation and releases

Depends on the enrollment contract from Phase 1.

- [x] Validate named boards starting from the existing `esp32dev` configuration.
  Record USB interface, flash requirements, BOOT/reset behavior, LED differences,
  and tested platform/browser combinations. Decision (2026-11-07): list only the
  tested ESP32-D0WD-V3 / CP210x `esp32dev` board; other boards are community
  contributions (README "Other boards"). All checks in [RELEASE.md](RELEASE.md)
  passed on 2026-12-16 with `ESP32-D0WD-V3 / CP2102` (`10c4:ea60`) and Firefox
  161.0.1 (aarch64).
- [x] Build versioned credential-free images, checksums, and build instructions
  in CI. Publication waits for physical verification.
  Choose/add a permissive firmware/relay license and review bundled dependency
  and asset notices before publishing distributions.
- [x] Add browser flashing where supported and a command-line fallback using
  the same released image; users must not need a compiler.
- [x] Connect local Wi-Fi setup and enrollment into one journey with useful
  failures for interrupted setup. Keep Wi-Fi credentials local.
- [x] Select a relay by opening its `/setup` page and restrict firmware trust to
  HTTPS certificates chaining to ISRG Root X1. Broader roots remain deferred.
- [x] Document USB updates, settings preservation, full erase warnings, and
  interrupted-flash recovery. Do not implement OTA in this phase.

**Done when:** someone outside development flashes a listed board from a clean
state, enrolls, and recovers or updates without operator-issued credentials.
Record actual board/browser smoke results.

## Phase 3 — First wake and self-hosting

Depends on Phases 1–2.

- [ ] Replace the primary operator-assisted quickstart with the tested DIY flow;
  preserve a separate operator reference. [QUICKSTART.md](QUICKSTART.md) is
  written; USAGE.md stays the operator reference. Remaining: one person outside
  development follows it unaided.
- [x] Document MAC discovery, BIOS/OS WoL setup, network isolation, and continuous
  ESP32 power. Describe tested wake conditions rather than universal PC support.
  See [WAKE-ON-LAN.md](WAKE-ON-LAN.md); only the Linux PC wake is tested.
- [x] Verify messages distinguish ESP32 presence and relay handoff from successful
  target wake; document retry behavior. The dashboard shows Online/Offline for
  the board and "Delivered to your WakeBox" (not "woke") for a 200; a 202 says
  the board didn't respond. Behavior is documented in WAKE-ON-LAN.md.
- [ ] Test/document a fresh HTTPS relay deployment, SQLite persistence,
  self-service enrollment, updates, and backup/restore. Binary/systemd first;
  [SELF-HOSTING.md](SELF-HOSTING.md) is written and its server steps passed in a
  clean Debian 13 container on 2026-11-07 (checksums, install, TLS, invites,
  persistence, upgrade across migrations, backup/restore). Remaining: a real
  Let's Encrypt certificate with a board, and the systemd sandbox on a fresh host.
  container packaging is optional.
- [ ] Test moving a board from hosted to independent relay, including old-service
  revocation and issuing a new bookmark.
- [x] Replace hardware pricing, batch waitlist, and lifetime promises on the site
  with required hardware, setup, contributions, and self-hosting. The relay now
  serves the website; the former standalone site and its waitlist service were
  removed from the repository, and no waitlist database is deployed.
- [ ] Extend CI to cover reproducible firmware builds alongside the existing relay
  checks and firmware relinking verification.

**Done when:** a new user follows the docs to achieve an off-LAN wake with
either relay option. Public copy describes available behavior.

## Phase 4 — Bounded hosted pilot

Depends on Phases 1–3 and the operational checks below. Implementing enrollment
does not mean unrestricted registration should immediately open.

- [x] Verify live TLS/proxy configuration, secret redaction, and the rate-limited
  contact form used to request an invite. The live `/security` page directs
  private reports through that form; `security.txt` points to the page.
- [x] Review log retention and publish a complete privacy notice. The relay
  serves `/privacy` (software facts plus an operator section from
  `WAKEBOX_OPERATOR_NOTICE`); the hosted notice is `deploy/privacy-operator.html`
  with 14-day journal retention (`deploy/journald-retention.conf`), deployed on
  2026-11-17.
- [x] Enable daily scheduled SQLite backups with seven-day local retention and
  perform a restore drill. The newest backup was decompressed into an isolated
  database, passed SQLite integrity checks, and served successfully from the
  current relay binary on a loopback-only listener with enrollment disabled.
- [x] Configure protected off-host backup storage and repeat the relay restore
  drill from that destination. A home NAS pulls the daily archives over
  Tailscale (`deploy/nas-backup-pull.sh`) through a key restricted to read-only
  rsync of an export directory (`deploy/backup-serve.sh`), verifies the newest
  archive, keeps 30 days, and reports success to the VPS journal. On 2026-11-07
  the NAS copy was restored and served by the production relay binary on a
  loopback-only listener with enrollment disabled; row counts matched live.
- [x] Exercise capacity limits and disable/re-enable enrollment. Set initial
  limits using observed resource usage and the hosting budget. Measured
  2026-11-07 (see USAGE.md "Capacity"): every configured limit returns its
  documented status, disabling enrollment blocks only new registrations, and the
  defaults stay as pilot values. Fixed on the way: long-polls could fill the
  shared request budget at ~290 boards, a full rate-limit table locked out new
  clients for hours, and `WAKEBOX_MAX_BOOKMARKS` was ignored by the CLI.
- [x] Add an optional contribution link without gating wakes or creating product
  accounts. Choose the provider before publishing the privacy copy. Implemented
  as `WAKEBOX_CONTRIBUTE_URL` (footer, hosting section, privacy notice) and
  configured with GitHub Sponsors (`deploy/relay-privacy.conf`).
- [ ] Invite a small group with their own supported boards. Collect voluntary
  setup feedback, off-LAN wake results, repeat-use feedback, and support time.
- [ ] Record monthly hosting, backup/domain costs, net contributions, and
  shortfall. Review after the first full month of pilot use.

**Done when:** external users operate and recover their devices, support is
manageable, and costs and funding are visible. If costs are not covered,
explicitly choose to subsidize, limit enrollment, or evaluate a relay fee.
A payment system is a separate scope decision.

## Later, when justified by use

- Target-specific wake-only links with independent revocation for friends.
- Signed remote updates with a reviewed trust and recovery design.
- Additional boards and improved target troubleshooting/discovery.
- Optional front-panel power control: wire the board to the motherboard's
  front-panel header through optocouplers (e.g. PC817), so the board is
  electrically isolated from the PC. A short press on `PWR_SW` powers on; a
  ~5 s hold forces off. Reading the `PWR_LED` header reports whether the PC is
  actually on. This covers what Wake-on-LAN cannot: a frozen OS, and power
  states where the NIC is not armed (e.g. after an unclean shutdown or AC
  loss). It does not help when the PSU has latched off after a protection trip
  with mains still present; that needs mains cycling. Motivated by a
  2026-11-20 unclean desktop shutdown (freeze or power loss; cause unknown):
  the ESP32 delivered two wakes but the PC stayed down. Needs a new relay command, wiring docs, and a decision on who
  may force power off.
- Required relay payments if contributions do not meet the cost goal.

Hardware sales, desktop agents, native apps, fleet management, and general LAN
automation are outside this roadmap. Deferred items are not commitments.

## Decisions still needed

| Decision | Resolve by |
|---|---|
| Exact named supported board | Decided: tested ESP32-D0WD-V3 / CP210x `esp32dev` only; others by contribution |
| Distribution package verification | Phase 2, before release publication; project license is MIT |
| Hosted limits, contribution provider | Phase 4, before external pilot access |
| Data retention | Decided: 14-day logs, 7/30-day backups, short-lived IP records (see /privacy) |
| Whether a required fee is needed and what it would be | After measured hosting and contribution results |

Related: [security](SECURITY.md), [current operator setup](USAGE.md),
[repository overview](../README.md).
