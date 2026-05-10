# Security model

> **Note**: this is the target security posture for the productized WakeBox.
> The current Telegram-based prototype has none of these mitigations — it
> uses `setInsecure()` for TLS, hardcoded chat-ID auth, no firmware signing.
> Acceptable for a personal project on a home network, **not** acceptable
> for shipping units to customers.

## Threat model

### What we protect (in priority order)

1. **Customer's home LAN integrity** — a compromised WakeBox would be a persistent foothold on the user's network. Worst-case scenario.
2. **Relay availability and integrity** — single point of compromise affects every customer simultaneously.
3. **Customer accounts** — email and (eventually) payment info.
4. **Wake-pattern privacy** — *when* a user wakes their PC implies presence at home.

### What we explicitly don't over-engineer for

- **Single device theft**: low impact. Wi-Fi password is changeable, target MACs are useless off the LAN, ability to wake an idle PC is annoying not dangerous.
- **Single bearer token leak**: ditto. Worst case someone wakes your PC at 3 AM.
- **WoL packet injection on the LAN**: WoL is unauthenticated by design. Anyone on the LAN can already wake anything that supports it. We don't try to fix this.

### Adversary classes

- **Opportunistic** — scanning the relay for known IoT-cloud vulnerabilities
- **Targeted (one user)** — partner abuse / corporate espionage; low likelihood, real impact
- **Mass-scale** — wanting to weaponize the fleet via OTA or relay compromise; **highest priority threat**

## Trust boundaries

```
[ User device + browser ]
        │ TLS, session cookie
[ PWA (our origin) ]
        │ TLS, session cookie
[ Relay backend ] ←──→ [ DB ]
        ↑ TLS, bearer token (per device)
[ ESP32 firmware ]  ← stores secrets in NVS
        ↑ Wi-Fi (WPA2-PSK, user's network)
[ Home LAN ]
        ↓ UDP/9 broadcast (no auth — by WoL spec)
[ Target PCs ]
```

## Mitigations per surface

### Device firmware

- **Signed firmware (ECDSA-secp256r1)**. Public key burned into firmware at build. Bootloader and OTA path both verify before installing. **Non-negotiable for v1**: without it, a compromise of the relay or update CDN turns into a botnet of customer-LAN devices.
- **Per-device factory secret** (32 random bytes). Stored in NVS at flash time, never transmitted in plaintext after that. Used to authenticate to the relay during pairing.
- **No remote shell, no debug commands** in production builds. `CORE_DEBUG_LEVEL=0`. No "magic packet to enter setup mode."
- **Watchdog timer** ensures crashes reboot rather than hang in a weird state.
- **Reset path**: hold reset button 10s → wipe NVS → return to AP mode. Server-side: device record marked re-claimable, original owner emailed.
- *Out of scope for v1*: hardware flash encryption (eFuses). Adds factory complexity. Re-evaluate at v2 (~1k units).

### Provisioning (the actually-hard part)

The trust bootstrap problem: how does the relay know "this device belongs to that user"?

- **Per-device factory secret** + **claimable-once model**:
  - Each device ships with `device_id` (8-char, on QR label) + `device_secret` (32 random bytes, in NVS only).
  - Server has a factory-time table of `(device_id, hash(device_secret))`.
  - User scans QR via PWA → POST `/v1/devices/claim` → server marks device as owned by that user.
  - **A device can only be claimed once**. Subsequent claim attempts by other accounts are rejected.
  - Device, after Wi-Fi setup, calls `/v1/devices/pair` with `HMAC(device_secret, timestamp + device_id)`. Server verifies HMAC, sees the claim, issues a bearer token.
- **Replay protection**: pairing HMAC includes a recent timestamp; server rejects if >5 minutes old.
- **What if attacker has the QR code?** They need physical access to the device AND it must be unclaimed. After the first legitimate claim, even with the QR they can't claim it.
- **Reset for legitimate transfer**: 10s button hold wipes NVS *and* notifies the server (signed message: "I am being factory-reset"). Server marks the device re-claimable.

### Transport (device ↔ relay)

- **TLS 1.2+** with standard CA validation. Relay uses Let's Encrypt.
- **No cert pinning in v1** — SPKI pinning is correct at scale, but for 50 units the operational risk of a cert misconfiguration bricking devices outweighs the marginal security gain. Add in v2.
- **Bearer token in `Authorization: Bearer ...` header**. Never in URL. (URLs end up in CDN logs, browser history, etc.)
- **Tokens are 32-byte URL-safe random**. Server stores `hash(token)` only — DB leak doesn't expose live tokens.

### Relay backend

- **Cloudflare in front** for TLS termination, DDoS mitigation, basic WAF, edge rate-limiting.
- **Application-level rate limits**:
  - Per-account: 60 wake commands/hour (generous for normal use)
  - Per-IP unauth: 10 requests/minute (signup, login attempts)
  - Per-device-pair: 1 per 60s (no replay flooding)
- **No plaintext secrets in env**. Use a secret manager (Doppler, Infisical) or sealed env files.
- **Audit log** of admin actions: claim resets, manual token revocations, firmware uploads. Retain 1 year.
- **Minimal data retention**:
  - Poll requests: not logged (high volume, no value)
  - Wake events: deleted after 7 days
  - Auth events: 90 days
  - IP addresses: hashed at write time, full IP retained 24h max

### PWA / user accounts

- **Magic-link auth** via email. No passwords, no password reset flow.
- Tokens: 32-byte URL-safe random, 15-minute expiry, single-use, deleted after use.
- Email service: Resend (or equivalent transactional provider with proper SPF/DKIM/DMARC).
- Session cookies: `HttpOnly`, `Secure`, `SameSite=Lax`, 30-day rotating.
- **Email is the auth factor** — if a user's email is compromised, the attacker can sign in. Document this in the privacy policy.
- 2FA (TOTP) deferred to v1.5 — magic-link + email account security is reasonable for a beta; revisit once we have customers who'd benefit.

## v1 vs v2 hardening

### Must ship in v1

- [x] Signed firmware (ECDSA, key kept on Yubikey or air-gapped laptop)
- [x] Per-device factory secret + HMAC pairing
- [x] Claim-once model on relay
- [x] Bearer tokens stored as hashes
- [x] TLS with standard CA validation
- [x] Cloudflare in front of relay
- [x] Per-account rate limits
- [x] Minimal data retention (no poll logs, 7d wake retention)
- [x] 2FA on user accounts
- [x] `security.txt` with disclosure email

### v2 (before scaling past ~1k units)

- [ ] Hardware flash encryption + secure boot (eFuses) for production firmware
- [ ] SPKI cert pinning on device
- [ ] Bearer token rotation (90-day TTL, refresh via factory secret)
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

Action: publish disclosure policy at `wakebox.io/security` and `/.well-known/security.txt` from day one. Don't sell devices we can't commit to maintaining.

### GDPR

- Privacy policy on website (cookies, what we log, deletion process)
- Lawful basis: legitimate interest (operating the service)
- Data Processing Agreements (DPAs) with VPS provider, Cloudflare
- Account deletion → cascade-delete devices, claim records, wake history
- Don't log personal data unnecessarily (no IP past 24h, no MAC outside the DB record)

## Disclosure policy (sketch)

- Email: `security@wakebox.io`
- PGP key published at `wakebox.io/.well-known/security.txt`
- Initial response target: 72h
- Disclosure window: 90d, negotiable for high-severity
- Hall of fame credit + swag for valid reports (cash bounty deferred to post-revenue)

## Open questions

- **Custom CA / self-hosted relay**: power users want to point at `relay.theirhome.com`. Requires letting them ship their own cert root (or accept self-signed). Defer to v2.
- **End-to-end encryption?** Currently the relay can read commands, so we know "user U woke device D at time T." E2E would prevent that but adds significant complexity and breaks server-side rate limiting / abuse detection. Probably never worth it for this use case.
- **Firmware signing key compromise**: catastrophic. Yubikey + offline signing host for v1 is reasonable but rotate the public key periodically (require devices to re-trust via a chained signature). Plan a key-rotation flow before v1 ships.
- **Hostile customer scenarios**: a customer with a tampered device sending spam pairing requests to inflate metrics or burn DB rows. Per-IP rate limiting handles most cases; relay should reject pairing attempts that lack valid HMAC immediately.
