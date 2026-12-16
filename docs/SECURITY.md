# Security model

Updated: 2026-09-16.

Related: [product scope](DESIGN.md), [architecture](ARCHITECTURE.md),
[release roadmap](ROADMAP.md).

## Trust boundaries

The browser authenticates with a secret dashboard URL. The ESP32 authenticates
with a bearer token and polls over HTTPS. The relay sees wake targets and can
submit wake commands. The ESP32 holds Wi-Fi credentials and sends
unauthenticated WoL packets inside the LAN.

Protect network credentials, prevent unauthorized control and ownership changes,
and keep enrollment and polling within the relay's resource budget. Anyone can
run modified firmware: registration cannot assume clients are authentic boards
or follow the published firmware's limits.

## Current protections and limits

| Surface | Implemented behavior / limit |
|---|---|
| Device and bookmark credentials | 32 random bytes; SHA-256 hashes stored for bearer tokens and bookmark secrets |
| Enrollment | Single-use invite required for registration; independent 32-byte owner/setup secrets, hashed storage, 30-minute expiry, atomic idempotent redemption, 24-hour receipts |
| Browser access | Bookmark authentication, device-scoped target lookups, no-referrer and no-store headers, CSP, credential redaction in relay request logs |
| Wake abuse | Per-bookmark debounce and per-device wake limit; bounded queue and short command lifetime |
| Unauthenticated requests | Registration requires an invite and also has a persistent five-per-IP/hour enrollment creation limit plus transactional pending/receipt/device caps; the access-request contact form is rate limited and stores only bounded attempts |
| Transport | Firmware validates HTTPS with its embedded root; relay can serve TLS or sit behind a TLS proxy |
| Device storage | Secrets in NVS; project does not configure hardware flash encryption or secure boot |
| Updates | USB flashing; no implemented signed OTA or firmware update API |
| Recovery | BOOT hold preserves credentials; recovery verifies the board secret, rotates polling auth, and deletes all old bookmarks atomically |

A dashboard bookmark is an owner credential: it allows target creation and
deletion and waking all targets on the device. A leak is broader than an
unwanted wake. Current shared bookmarks are not restricted guest access.
Target-specific, revocable wake-only links are deferred.

Legacy factory secrets remain in old SQLite rows but their credential version
cannot authenticate. New owner, setup, polling, and recovery credentials are
stored only as hashes. Recovery revocation occurs when redemption reaches the
relay; holding BOOT alone does not revoke access while the board is offline.

The fixed root certificate is a trust anchor, not leaf or SPKI pinning.
Self-hosted certificates must chain to a trusted root. Do not use disabled TLS
verification as the normal self-hosting path.

## Self-service enrollment properties

- Use unique, high-entropy, short-lived enrollment credentials. Published
  firmware has no common factory key, bearer token, or owner secret.
- Bind the enrolling browser and locally configured board before issuing owner
  access. Device IDs, MAC addresses, and public setup pages do not prove control.
- Atomically redeem credentials and define retries after interrupted requests
  without reopening completed enrollment to takeover.
- Keep Wi-Fi credentials local. Document setup AP and USB/local transfer
  protections, including nearby-user exposure during setup. USB setup sends only
  the relay pairing code (`WB1.`) while a setup session is active; home Wi-Fi
  credentials are entered only inside the board's local portal.
- Require a single-use invite for registration. Also bound enrollment by IP and
  total service capacity, expire abandoned records, cap persistent resource
  creation and concurrent polls, and provide an operator enrollment-disable
  switch. Rate limits alone do not bound storage growth.
- Redact enrollment secrets, tokens, owner URLs, and Wi-Fi passwords from
  application/proxy logs and browser-facing diagnostics.
- Define recovery for lost links, local reset, deleted relay records, and relay
  migration; state when old credentials stop working.
- Retain legacy rows for operator migration while returning
  `re_enrollment_required` from legacy routes and rejecting legacy bearer auth.

## Firmware releases

The initial DIY release uses explicit USB installation and updates from a
published release, with checksums and recovery instructions. Checksums detect
corruption but do not authenticate a release if both files are compromised.
Document the release source and protect publishing credentials.

Do not add remotely triggered updates without authenticated firmware,
verification on-device before installation, signing keys separated from the
relay, and tested interruption/recovery behavior. Hardware secure boot and
flash encryption are separate features; verifying an application update
signature does not establish either.

## Privacy and hosted operations

No product account or email is required after an invite is issued. Access
requests use the public, rate-limited contact form and are delivered to the
configured operator mailbox; the active relay does not maintain a separate
waitlist. This is not a claim of anonymity: IP addresses, device associations,
target labels/MACs, and request timing may identify or describe users. A
contribution provider may collect payment details under its own policies.

Before expanding the hosted pilot:

- Inventory application, proxy, hosting-provider, and contribution data handling.
  Publish a privacy notice reflecting actual behavior. The inventory is done and
  rendered at `/privacy`: database contents, IP records deleted after one hour
  (rate limits) or with the enrollment (at most 24 hours after completion), no
  IPs in relay request logs, no cookies. Owners delete targets themselves;
  device records are deleted by the operator on request (`relay delete-device`).
- Set and verify retention for logs, abandoned enrollments, deleted-device
  records, and backups. Do not claim a seven-day event purge or IP hashing
  policy that has not been implemented and checked in deployment.
- Document deletion/revocation using the accountless ownership model, including
  how backup retention affects deletion.
- Daily local SQLite backups are enabled with seven-day retention. The newest
  backup was decompressed into an isolated temporary database, passed SQLite's
  integrity check, and served successfully from the current relay binary on a
  loopback-only listener with enrollment disabled. Production was not stopped
  or modified during the drill.
- Off-host copies: a home NAS pulls the archives nightly over Tailscale. The VPS
  account it uses (`wbpull`) accepts one key, only from the NAS tailnet address,
  restricted by `deploy/backup-serve.sh` to read-only rsync of
  `/var/backups/wakebox-export` plus a success report; no shell, forwarding or
  writes. The VPS cannot reach or delete the NAS copies. The NAS keeps 30 days,
  so deleted device records can persist in backups for up to 30 days. A restore
  drill from the NAS copy passed on 2026-11-07.
- `security.txt` points to the live `/security` page, which directs reports
  through the working contact form. No response-time commitment is advertised.

The repo contains operational scripts and historical deployment notes; this
document does not certify current hosted configuration. Legal obligations
depend on the service and distribution model. The previous hardware-sales
compliance timeline is not an operative release checklist or legal assessment.

## Deferred work

Scoped sharing, remote updates, hardware secure boot/flash encryption, periodic
credential rotation, and independent review can be assessed after the DIY flow
works. They do not justify postponing enrollment isolation, TLS validation,
resource limits, recovery, or basic hosted data protection.
