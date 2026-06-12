# Security model

> **Note**: this is the target security posture for the productized WakeBox.
> Slice 1 ships with no TLS, no auth, no firmware signing — acceptable for a
> personal LAN prototype, **not** acceptable for shipping units to customers.
> Slice 2 introduces bearer-token + bookmark-URL auth. Signing, TLS, and the
> full pairing flow land in Slice 3+.

## Auth model (one paragraph)

WakeBox doesn't use email, passwords, or user accounts. Authentication is
based on two kinds of opaque random tokens:

- **device_token** — 32-byte random, lives in the device's NVS, sent on every
  request to `/v1/poll` as `Authorization: Bearer <device_token>`. The relay
  stores only `hash(device_token)`.
- **bookmark secret** — 32-byte random, embedded in the URL the user
  bookmarks. The relay stores only `hash(bookmark_secret)`. Possession of the
  URL equals access. No login screen; the URL itself is the credential.

Both tokens are issued by the relay during pairing (Slice 3+) or seeded by
the `relay create-device` / `relay create-bookmark` CLI subcommands (Slice 2).

## Threat model

### What we protect (in priority order)

1. **Customer's home LAN integrity** — a compromised WakeBox would be a persistent foothold on the user's network. Worst-case scenario.
2. **Relay availability and integrity** — single point of compromise affects every customer simultaneously.
3. **Wake-pattern privacy** — *when* a user wakes their PC implies presence at home.

Notably absent from this list: "customer accounts." We don't have any. The
privacy story flows from this design choice.

### What we explicitly don't over-engineer for

- **Single device theft**: low impact. Wi-Fi password is changeable, target MACs are useless off the LAN, ability to wake an idle PC is annoying not dangerous.
- **Single bookmark URL leak**: low impact. Same threat profile as a stolen password — annoying, contained, recoverable. Worst case someone wakes your PC at 3 AM. User holds the device reset button to invalidate.
- **WoL packet injection on the LAN**: WoL is unauthenticated by design. Anyone on the LAN can already wake anything supporting it. We don't try to fix this.

### Adversary classes

- **Opportunistic** — scanning the relay for known IoT-cloud vulnerabilities
- **Targeted (one user)** — partner abuse / corporate espionage; low likelihood, real impact
- **Mass-scale** — wanting to weaponize the fleet via OTA or relay compromise; **highest priority threat**

## Trust boundaries

```
[ User device + browser ]
        │ TLS, bookmark secret in URL path
[ Relay backend ] ←──→ [ DB ]
        ↑ TLS, device_token in Authorization header
[ ESP32 firmware ]  ← stores secrets in NVS
        ↑ Wi-Fi (WPA2-PSK, user's network)
[ Home LAN ]
        ↓ UDP/9 broadcast (no auth — by WoL spec)
[ Target PCs ]
```

The relay is the keystone: if compromised, an attacker could push commands
to every device. Mitigations focus disproportionately on this surface.

## Mitigations per surface

### Device firmware

- **Signed firmware (ECDSA-secp256r1)**. Public key burned into firmware at build. Bootloader and OTA path both verify before installing. **Non-negotiable for v1**: without it, a compromise of the relay or update CDN turns into a botnet of customer-LAN devices.
- **Per-device factory secret** (32 random bytes). Stored in NVS at flash time, never transmitted in plaintext after that. Used during the pairing handshake to bootstrap the device_token.
- **No remote shell, no debug commands** in production builds. `CORE_DEBUG_LEVEL=0`. No "magic packet to enter setup mode."
- **Watchdog timer** ensures crashes reboot rather than hang in a weird state.
- **Reset path**: hold reset button 10s → wipe NVS → return to AP mode. Server-side: device's existing bookmarks and device_token are invalidated; user re-pairs to issue new ones.
- *Out of scope for v1*: hardware flash encryption (eFuses). Adds factory complexity. Re-evaluate at v2 (~1k units).

### Provisioning (the actually-hard part)

The trust bootstrap problem: how does the user prove "I am the legitimate owner of this device"?

- **Per-device factory secret** + **QR-as-claim-token**:
  - Each device ships with `device_id` (`WB-` + 8 hex chars, on QR label) + `factory_secret` (32 random bytes, in NVS only) + a one-shot **pair_token** encoded in the QR.
  - Server stores `(device_id, factory_secret, pair_token_hash)`. The `factory_secret` is stored **plaintext** (not hashed) because HMAC verification needs the secret itself, not a hash. The `pair_token` is stored as its hash — server only ever needs to compare against an incoming raw value. See "Storage of `factory_secret`" below for the threat model around this choice.
  - User scans QR via PWA → POST `/v1/devices/claim {device_id, pair_token}` → server validates the pair_token, sets `claimed_at`, generates a bookmark URL, returns it to PWA.
  - **A pair_token is single-use per claim**. A successful claim sets `claimed_at`; subsequent claim attempts against the same device return 410 *unless* a successful re-pair has cleared `claimed_at` (see reset path below).
  - Device, after Wi-Fi setup, calls `/v1/devices/pair {device_id, ts, hmac}` where `hmac = HMAC-SHA256(factory_secret, "v1\n" + device_id + "\n" + ts)`, base64url-encoded. Server reads the stored `factory_secret`, recomputes the expected HMAC, constant-time compares, and on success issues a `device_token`.
- **Replay protection**: `ts` must fall within `[server_now - 300, server_now + 30]` seconds (asymmetric — devices lag NTP, they don't run ahead). A monotonic `last_pair_ts` column rejects any `ts <= last_pair_ts` for the same device, closing the in-window replay gap.
- **Anti-enumeration**: `/v1/devices/claim` collapses "unknown device" and "wrong pair_token" into a single 404. `/v1/devices/pair` collapses "unknown device", "wrong HMAC", and "stale ts" into a single 401. A scanner cannot use either endpoint to enumerate valid `device_id`s.
- **What if an attacker has the QR code (e.g. photographed it on a shelf)?** They can claim it once if it hasn't been claimed yet. After a legitimate claim, the device's `claimed_at` is set and further claims 410. A reset on the legitimate user's device clears `claimed_at` (via a fresh re-pair handshake the device performs against the still-known `factory_secret`); the attacker's older photo of the same QR remains useless unless they also win the race to claim within the reset window.
- **Storage of `factory_secret`**: stored plaintext in the `devices` table column. Threat model: a DB-only leak (no VPS shell access) exposes the ability to forge a valid pair for *any* provisioned device at any time — a fresh `ts` always falls inside the replay window, so neither `paired_at` nor `last_pair_ts` *prevents* the forgery. What they buy us is that a forged takeover of an already-paired device is *detectable and disruptive* rather than silent: the forged pair must use a `ts` greater than the device's last legitimate one, which overwrites and thereby revokes the legitimate user's `device_token` and makes its bookmarks 404 — noticeable, not invisible. Acceptable for v1; envelope-encrypt with a master key in the systemd `EnvironmentFile=` is a v2 item, tracked below.

### Transport (device ↔ relay, browser ↔ relay)

- **TLS 1.2+** with standard CA validation. Relay uses Let's Encrypt.
- **No cert pinning in v1** — SPKI pinning is correct at scale, but for the first 50 units the operational risk of a cert misconfiguration bricking devices outweighs the marginal security gain. Add in v2.
- **`device_token` in `Authorization: Bearer ...` header**. Never in URL.
- **Bookmark secret in URL path** (`/d/<secret>`). This is *unavoidable* — the URL has to encode the credential for bookmarking to work. Mitigations:
  - HTTPS everywhere — secrets never traverse cleartext
  - Don't log full URLs server-side — strip the secret from log entries (log only the device_id resolved from it)
  - No referrer leaks — set `Referrer-Policy: no-referrer` on all responses
- **Tokens are 32-byte URL-safe random**. Server stores `hash(token)` only — DB leak doesn't expose live tokens.

### Relay backend

- **Cloudflare in front** for TLS termination, DDoS mitigation, basic WAF, edge rate-limiting.
- **Application-level rate limits**:
  - Per-device-token: 60 wake commands/hour (generous for normal use)
  - Per-IP unauthenticated: 10 requests/minute (claim, pair)
  - Per-bookmark: 1 wake / 5s (debounce double-taps without rate-limiting actual usage)
- **No plaintext secrets in env**. Use a secret manager (Doppler, Infisical) or sealed env files. Relay-internal signing keys held offline.
- **Minimal data retention**:
  - Poll requests: not logged (high volume, no value)
  - Wake events: deleted after 7 days
  - IP addresses: hashed at write time, full IP retained 24h max
- **Audit log** of admin actions: device deletions, manual token revocations, firmware uploads. Retain 1 year.

### PWA / bookmark URLs

- **The URL is the credential.** Treat it like a password — never email it, never paste in chat support.
- **HttpOnly cookies don't help us** (the secret is in the URL, not a cookie), so we can't use the usual cookie hardening. Compensate with:
  - `Referrer-Policy: no-referrer` on every response
  - `Cache-Control: no-store` on the dashboard page (don't let shared computers cache it)
  - Optional: client-side JS that strips the secret from the URL bar after load and replaces it with `/d/dashboard` (cosmetic; URL still works)
- **Reset is the recovery flow**: hold the device's reset button → all bookmarks for that device are invalidated server-side → user re-pairs to issue new ones.
- **No 2FA** — there's no account to add a second factor to. Defense is "the URL stays secret, and if it leaks, you reset."

## v1 vs v2 hardening

### Must ship in v1

- [x] Signed firmware (ECDSA, key kept on Yubikey or air-gapped laptop)
- [x] Per-device factory secret + HMAC pairing
- [x] Single-use claim tokens (QR can only claim a device once)
- [x] Bearer tokens stored as hashes
- [x] TLS with standard CA validation
- [x] Cloudflare in front of relay
- [x] Per-token rate limits
- [x] Minimal data retention (no poll logs, 7d wake retention)
- [x] `Referrer-Policy: no-referrer` on PWA responses
- [x] `security.txt` with disclosure email

### v2 (before scaling past ~1k units)

- [ ] Hardware flash encryption + secure boot (eFuses) for production firmware
- [ ] SPKI cert pinning on device
- [ ] Envelope-encrypt `factory_secret` column (master key in systemd `EnvironmentFile=`) — closes the DB-only-leak forging window described above
- [ ] device_token rotation (90-day TTL, refresh via factory secret)
- [ ] Audit log on relay (90d retention) with admin-action review process
- [ ] Hardware HSM for firmware signing (Yubikey works for v1, dedicated HSM for v2)
- [ ] Bug bounty program (HackerOne or Intigriti)
- [ ] Penetration test by external firm

## Compliance

### EU Cyber Resilience Act (CRA)

In force ~2027, mandatory for all connected products sold in EU.

- **Vulnerability handling process**: published `security.txt`, response targets
- **5-year minimum security update commitment from time of last sale** — factor into BOM/financial model
- **Documentation of security architecture** — this document plus a threat model is a starting point
- **CE marking** will eventually require security conformance demonstration

Action: publish disclosure policy at `wakebox.tech/security` and `/.well-known/security.txt` from day one. Don't sell devices we can't commit to maintaining.

### GDPR

Almost nothing applies, by design. We don't collect personal data: no email,
no name, no payment info (one-time hardware sale, no recurring billing yet).

What we *do* process:

- **IP addresses** during requests — personal data under GDPR. Lawful basis:
  legitimate interest (operating the service). Retained 24h max as plaintext,
  hashed-and-aggregated thereafter.
- **MAC addresses** (wake targets) — not personal data under GDPR alone
  (they're identifiers of devices, not people).
- **Wake events** — when a user wakes a device. Deleted after 7 days.

What we therefore don't need: account-deletion flows, data-export flows,
elaborate consent dialogs. A short privacy policy on the website covers the
ground. DPAs with VPS provider and Cloudflare. That's it.

This is significantly less compliance work than the email-based design we
considered earlier. It's a real benefit of the no-accounts approach.

## Disclosure policy (sketch)

- Email: `security@wakebox.tech`
- PGP key published at `wakebox.tech/.well-known/security.txt`
- Initial response target: 72h
- Disclosure window: 90d, negotiable for high-severity
- Hall of fame credit + swag for valid reports (cash bounty deferred to post-revenue)

## Open questions

- **Custom CA / self-hosted relay**: power users want to point at `relay.theirhome.com`. Requires letting them ship their own cert root (or accept self-signed). Defer to v2.
- **End-to-end encryption?** Currently the relay can read commands, so it knows "bookmark B woke device D at time T." Doesn't link to a person (no accounts) but the bookmark/device pair is observable. E2E encryption would prevent even that, but adds significant complexity and breaks server-side rate limiting / abuse detection. Probably not worth it for this use case.
- **URL-in-history risk**: bookmark secrets are in browser history. Hostile shared-computer scenario could leak. We can't fully prevent — guidance is "use your phone, not a shared computer." For paranoid users, generate-and-revoke multiple bookmarks frequently.
- **Firmware signing key compromise**: catastrophic. Yubikey + offline signing host for v1 is reasonable but rotate the public key periodically (require devices to re-trust via a chained signature). Plan a key-rotation flow before v1 ships.
