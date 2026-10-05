# DIY release roadmap

Updated: 2026-10-05. Status: invite-only hosted pilot is deployed; browser
enrollment and an off-LAN Linux PC wake are confirmed. Remaining physical recovery,
Wi-Fi changes, two-board isolation, and off-host backup are pending.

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

- [ ] Validate named boards starting from the existing `esp32dev` configuration.
  Record USB interface, flash requirements, BOOT/reset behavior, LED differences,
  and tested platform/browser combinations.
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
  preserve a separate operator reference.
- [ ] Document MAC discovery, BIOS/OS WoL setup, network isolation, and continuous
  ESP32 power. Describe tested wake conditions rather than universal PC support.
- [ ] Verify messages distinguish ESP32 presence and relay handoff from successful
  target wake; document retry behavior.
- [ ] Test/document a fresh HTTPS relay deployment, SQLite persistence,
  self-service enrollment, updates, and backup/restore. Binary/systemd first;
  container packaging is optional.
- [ ] Test moving a board from hosted to independent relay, including old-service
  revocation and issuing a new bookmark.
- [ ] Replace hardware pricing, batch waitlist, and lifetime promises on the site
  with required hardware, setup, contributions, and self-hosting. Review existing
  waitlist consent before changing its use.
- [ ] Extend CI to cover the site and reproducible firmware builds alongside
  existing relay checks.

**Done when:** a new user follows the docs to achieve an off-LAN wake with
either relay option. Public copy describes available behavior.

## Phase 4 — Bounded hosted pilot

Depends on Phases 1–3 and the operational checks below. Implementing enrollment
does not mean unrestricted registration should immediately open.

- [x] Verify live TLS/proxy configuration, secret redaction, and the rate-limited
  contact form used to request an invite. The live `/security` page directs
  private reports through that form; `security.txt` points to the page.
- [ ] Review log retention and publish a complete privacy notice.
- [x] Enable daily scheduled SQLite backups with seven-day local retention and
  perform a restore drill. The newest backup was decompressed into an isolated
  database, passed SQLite integrity checks, and served successfully from the
  current relay binary on a loopback-only listener with enrollment disabled.
- [ ] Configure protected off-host backup storage and repeat the relay restore
  drill from that destination. Local backups do not protect against VPS disk loss.
- [ ] Exercise capacity limits and disable/re-enable enrollment. Set initial
  limits using observed resource usage and the hosting budget.
- [ ] Add an optional contribution link without gating wakes or creating product
  accounts. Choose the provider before publishing the privacy copy.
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
- Required relay payments if contributions do not meet the cost goal.

Hardware sales, desktop agents, native apps, fleet management, and general LAN
automation are outside this roadmap. Deferred items are not commitments.

## Decisions still needed

| Decision | Resolve by |
|---|---|
| Exact named supported board | Phase 2 physical verification, before publishing images |
| Distribution package verification | Phase 2, before release publication; project license is MIT |
| Hosted limits, contribution provider, data retention | Phase 4, before external pilot access |
| Whether a required fee is needed and what it would be | After measured hosting and contribution results |

Related: [security](SECURITY.md), [current operator setup](USAGE.md),
[repository overview](../README.md).
