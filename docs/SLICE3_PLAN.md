# Slice 3 — pairing & provisioning

> **Historical plan.** Operator provisioning, pairing, claim, and captive-portal
> code are now present; the original status below was not maintained. Factory
> shipment assumptions are superseded by [the DIY roadmap](ROADMAP.md).
> See [architecture](ARCHITECTURE.md) for current behavior and the planned transition.

> **Status: not started.** Goal: deliver the QR-scan provisioning flow from
> `ARCHITECTURE.md §Provisioning` and `SECURITY.md §Provisioning` end-to-end,
> so a stranger can be handed a sealed WakeBox, scan the sticker, type their
> Wi-Fi password into the captive portal, and end up with a working bookmark
> URL — without the operator ever touching `relay create-device` or
> `secrets.h`.

## Headline change

Slice 1 and 2 hardcoded the device credentials at flash time:

```c
#define WIFI_SSID       "marxmarx"
#define WIFI_PASSWORD   "..."
#define RELAY_URL       "https://wakebox.tech"
#define DEVICE_TOKEN    "KCU8..."   // from `relay create-device`
```

That's fine for one author-flashed test unit. It is not fine for a customer
who is supposed to be the one who knows their own Wi-Fi password. Slice 3
replaces the constants with NVS-backed runtime state populated by a real
pairing handshake:

- **Factory step** flashes only `device_id` + `factory_secret` (+ `relay_url`,
  invariant per build). Everything else is empty.
- **User step** sets `wifi_ssid` / `wifi_pass` (captive portal) and
  `device_token` (pair handshake).

After Slice 3, `firmware/include/secrets.h.example` shrinks to one constant
(`RELAY_URL`), and the build command for a new unit becomes:

```fish
env WAKEBOX_DEVICE_ID='WB-...' WAKEBOX_FACTORY_SECRET='...' pio run -e factory -t upload
```

…which is what `relay provision-device` will print for you. (`pio run` has no
`-D` option; the per-unit values pass via environment variables that
platformio.ini's `${sysenv.*}` interpolation turns into C-string macros.)

## Scope

**In scope:**

- Schema migration `002_pairing.sql`: add `factory_secret`,
  `pair_token_hash`, `claimed_at`, `paired_at`, `last_pair_ts` columns to
  `devices`.
- `relay provision-device --label "..."` CLI: generate the three secrets,
  insert the row, print the QR URL + the `pio run` command.
- Two new unauthenticated relay endpoints: `POST /v1/devices/claim`,
  `POST /v1/devices/pair`. Both fall under the existing per-IP unauth
  bucket from Slice 2.5 Phase C.
- PWA `/setup` page: the QR target. Renders the claim form, calls
  `/v1/devices/claim`, displays the resulting bookmark URL.
- Firmware refactor: NVS storage layer; AP mode with full captive portal
  (DNS hijack + iOS/Android/Windows portal detection); pair handshake on
  first connect.
- Reset path: 10s hold of `GPIO0` (the boot button) → wipe user NVS keys
  → reboot into AP mode. Server-side, a fresh pair handshake from a
  previously-paired device revokes the old `device_token` and all
  bookmarks for that device.
- Acceptance test through the full server-side flow (`provision-device`
  → claim → pair → poll → wake).
- End-to-end manual smoke with a real ESP32 from a freshly-flashed
  factory build.
- Doc updates: `USAGE.md §Provisioning` replaces the `create-device` +
  `create-bookmark` runbook with the new flow; `SECURITY.md` clarifies
  the `factory_secret` storage model (plaintext column, justified below).

**Out of scope (Slice 4+ / later):**

- OTA firmware updates + ECDSA signing — Slice 4. The pair endpoint
  issues `device_token`s but does not consult any firmware-version
  table; the device just runs whatever it was flashed with.
- Hardware flash encryption / secure boot (eFuses). v2 per
  `SECURITY.md §Device firmware`.
- Generic-binary factory build (serial-NVS programming). Per the
  user-confirmed plan, this is the future-state model; Slice 3 ships
  with per-unit PIO reflash. The runtime NVS reads land in this slice
  so the transition later is additive (~2-3h).
- Multi-bookmark UI ("share with family"). Schema already supports;
  Slice 3 doesn't expose it.
- Custom QR-sticker tooling. We define the URL format; printing is
  manual via any QR tool.
- `factory_secret` envelope encryption. Plaintext column for now;
  documented as a known risk under `Open decisions`.

## Approach

Same TDD shape as Slice 1/2/2.5: red-green-refactor with real
implementations, `:memory:` SQLite where applicable, `httptest.NewServer`
for the acceptance test. Phases A–E are server-side (Go) and follow that
discipline. Phases F–G are firmware (C++) and run as manual smoke
checklists because PlatformIO Arduino code doesn't have a comparable
test harness — instead, the *server-side* unit tests cover the wire
contract (HMAC verification, claim atomicity, ts replay window), and the
firmware is verified end-to-end against the real relay in Phase H.

## Phase 0 — schema review + doc alignment (~1h)

Before code. Two small docs deltas so the implementation has a single
source of truth.

| Step | Doc | Change |
|---|---|---|
| 0.1 | `ARCHITECTURE.md §Provisioning` | Confirm QR URL points at `wakebox.tech/setup` (currently says `wakebox.io/setup`). Adjust step 9 to use the wire format chosen below (`{device_id, ts, hmac}` JSON, HMAC over `"v1\n" + device_id + "\n" + ts`). |
| 0.2 | `SECURITY.md §Provisioning` | Replace "Server has a factory-time table of `(device_id, hash(factory_secret), hash(pair_token))`" with the actual model: `factory_secret` stored plaintext (justification: only useful for forging a single device's `device_token`, which is itself gated by `paired_at`-state machine; envelope encryption deferred to v2). `pair_token` stays as `pair_token_hash`. |
| 0.3 | `ARCHITECTURE.md §Storage` | Update `devices` schema to include the four new columns. |

Result: docs and code agree from day one of Phase A. No retrofitting at
the end.

## Phase A — store layer for pairing (~3-4h)

Migration + new methods, all unit-tested against `:memory:` SQLite.

**Migration `002_pairing.sql`:**

```sql
ALTER TABLE devices ADD COLUMN factory_secret  TEXT;   -- 32 bytes, base64url; NULL after retirement (post-v1)
ALTER TABLE devices ADD COLUMN pair_token_hash TEXT;   -- hash of one-shot QR token
ALTER TABLE devices ADD COLUMN claimed_at      DATETIME;
ALTER TABLE devices ADD COLUMN paired_at       DATETIME;
ALTER TABLE devices ADD COLUMN last_pair_ts    INTEGER; -- unix seconds; monotonic guard against pair replay
```

Existing Slice 1/2 devices (the author's hand-flashed unit) have NULL in
all five new columns. They continue to authenticate via
`device_token_hash` as before — the new columns are only consulted by
the two new endpoints, never by `/v1/poll`. No data migration needed.

| Step | Test | Behavior |
|---|---|---|
| A1 | `TestStore_PairingMigrationApplied` | After `store.New`, querying the new columns succeeds; existing Slice 2 device-token auth path still works. |
| A2 | `TestPairing_InsertProvisionedDevice` | `InsertProvisionedDevice(id, factory_secret, pair_token_hash, label)` round-trips through `GetDeviceByID`. |
| A3 | `TestPairing_ClaimAtomic_Success` | `ClaimDevice(id, raw_pair_token)` with matching token sets `claimed_at` and returns a fresh bookmark secret atomically. |
| A4 | `TestPairing_ClaimAtomic_AlreadyClaimed` | Second `ClaimDevice` call returns `ErrAlreadyClaimed`; bookmark count unchanged. |
| A5 | `TestPairing_ClaimAtomic_WrongToken` | `ClaimDevice` with wrong token returns `ErrNotFound`; `claimed_at` not set. |
| A6 | `TestPairing_RecordPair` | `RecordPair(id, device_token_hash, ts)` sets `paired_at` + `last_pair_ts`, returns success. |
| A7 | `TestPairing_RecordPair_RejectsStaleTs` | Second `RecordPair` with `ts <= last_pair_ts` returns `ErrStaleTs`. |
| A8 | `TestPairing_RecordPair_RevokesOldToken` | When called against a device that already has `paired_at` set, the *previous* `device_token_hash` is overwritten (not preserved). |
| A9 | `TestPairing_ResetUserState` | `ResetUserState(id)` clears `claimed_at`, `paired_at`, `last_pair_ts`, `device_token_hash`, and cascades-deletes bookmarks; leaves `factory_secret` + `pair_token_hash` intact. |

Implementation notes:

- All claim/pair mutations use `UPDATE … WHERE claimed_at IS NULL` (or
  the analogous `last_pair_ts < ?`) so atomicity is enforced at the SQL
  layer; no Go-side mutex.
- `RecordPair` and the bookmarks-cascade for re-pair happen in one
  `BEGIN; UPDATE devices …; DELETE FROM bookmarks WHERE device_id = ?;
  COMMIT;` block.
- `factory_secret` stored as base64url string (43 chars). Same encoding
  the firmware will read at provision-flash time, so no
  encoding-mismatch class of bug.

## Phase B — `relay provision-device` CLI (~1-2h)

New subcommand alongside `create-device` / `create-bookmark` (which
stay, retitled "(testing/dev only)" in `USAGE.md`).

```
$ relay provision-device --label "Customer #42"
device_id:       WB-3f9a01c2
factory_secret:  K9LpW...  (43 chars, keep secret)
pair_token:      H4mDx...  (43 chars, public — goes on the QR)

QR URL (encode as QR code on the sticker):
  https://wakebox.tech/setup?id=WB-3f9a01c2&pair=H4mDx...

To flash this unit (run from the firmware/ directory):
  env WAKEBOX_DEVICE_ID='WB-3f9a01c2' WAKEBOX_FACTORY_SECRET='K9LpW...' pio run -e factory -t upload
```

| Step | Test | Behavior |
|---|---|---|
| B1 | `TestCLI_ProvisionDevice_InsertsRow` | Run subcommand against a test store; assert `GetDeviceByID` returns the new device with `factory_secret` and `pair_token_hash` populated, `claimed_at`/`paired_at`/`last_pair_ts` NULL. |
| B2 | `TestCLI_ProvisionDevice_PrintsQRURL` | Captured stdout contains a URL parseable by `url.Parse` with both `id` and `pair` query params; both match what landed in the DB. |
| B3 | `TestCLI_ProvisionDevice_PrintsPIOCommand` | Captured stdout contains the `env WAKEBOX_DEVICE_ID=… WAKEBOX_FACTORY_SECRET=… pio run -e factory -t upload` flash command with the correct device-id and factory-secret values. |
| B4 | Update `USAGE.md §Provisioning` | New runbook section; the raw `create-device`/`create-bookmark` invocations move under "Testing / development only". |

## Phase C — `/v1/devices/claim` endpoint (~2-3h)

Unauth POST endpoint. Rate-limited by the existing per-IP unauth bucket
from Slice 2.5 Phase C (10 req/min/IP) — no new ratelimit scope needed.

**Request:**
```json
POST /v1/devices/claim
Content-Type: application/json

{"device_id": "WB-3f9a01c2", "pair_token": "H4mDx..."}
```

**Response (200):**
```json
{"bookmark_url": "https://wakebox.tech/d/<43-char-secret>"}
```

**Error responses:**
- `404 Not Found` — unknown `device_id` *or* wrong `pair_token`. We
  collapse these into one response so a scanner can't enumerate valid
  device_ids from the relay.
- `410 Gone` — `device_id` is known but `claimed_at` is already set. The
  user has hit reset; they should re-scan after the device boots into
  AP mode.
- `429 Too Many Requests` — per-IP unauth bucket exhausted.

| Step | Test | Behavior |
|---|---|---|
| C1 | `TestClaim_HappyPath` | Provision a device; POST `/v1/devices/claim`; assert 200 with a bookmark URL whose secret resolves through `WithBookmark` to the same device. |
| C2 | `TestClaim_UnknownDevice` | Bogus `device_id` → 404. |
| C3 | `TestClaim_WrongToken` | Known `device_id`, wrong `pair_token` → 404 (same response as unknown). |
| C4 | `TestClaim_AlreadyClaimed` | Claim once (success), claim again with same token → 410. |
| C5 | `TestClaim_MalformedJSON` | Body that isn't valid JSON → 400. |
| C6 | `TestClaim_RateLimited` | 11 claim attempts from the same `RemoteAddr` within a minute → 11th returns 429 with `Retry-After`. Verifies wire-up to the existing per-IP unauth bucket. |
| C7 | `TestClaim_LogRedaction` | `pair_token` does not appear in captured zerolog output (per Slice 2.5 Phase B convention; secrets in URL paths are stripped, secrets in JSON bodies must not be logged either). |

Implementation: handler in `internal/api/`, mounted at the root router
(no auth middleware). Uses `store.ClaimDevice` from Phase A.

## Phase D — `/v1/devices/pair` endpoint (~3-4h)

Unauth POST endpoint, also under the per-IP unauth bucket.

**Request:**
```json
POST /v1/devices/pair
Content-Type: application/json

{
  "device_id": "WB-3f9a01c2",
  "ts": 1779393116,
  "hmac": "..."   // base64url of HMAC-SHA256(factory_secret, "v1\n" + device_id + "\n" + ts)
}
```

**Response (200):**
```json
{"device_token": "<43-char-base64url>"}
```

**Error responses:**
- `401 Unauthorized` — `device_id` unknown, HMAC mismatch, or `ts`
  outside the ±5min window relative to server clock. Collapsed for the
  same reason as claim.
- `409 Conflict` — `ts <= last_pair_ts` for this device. Pure replay.
- `429 Too Many Requests`.

**Replay model:**
- `ts` must be within `[server_now - 300, server_now + 30]` seconds.
  Asymmetric because we expect device NTP to be lagging slightly, not
  ahead.
- `ts > last_pair_ts` enforced atomically in the DB update.
- After a successful pair on an already-paired device, `last_pair_ts`
  is updated to the new `ts` and the old `device_token_hash` is
  overwritten. Old bookmarks for the device are cascade-deleted.

**HMAC verification:**
- Server reads the plaintext `factory_secret` from the DB row (justified
  in Open decisions).
- Computes `expected = HMAC-SHA256(factory_secret, "v1\n" + device_id + "\n" + strconv.FormatInt(ts, 10))`.
- Constant-time compare with the supplied `hmac` (decoded as base64url).

| Step | Test | Behavior |
|---|---|---|
| D1 | `TestPair_HappyPath` | Provision + claim a device; POST `/v1/devices/pair` with valid HMAC + fresh `ts`; assert 200 with a `device_token` that authenticates a subsequent `/v1/poll`. |
| D2 | `TestPair_StaleTimestamp` | `ts = now - 600` → 401. |
| D3 | `TestPair_FutureTimestamp` | `ts = now + 600` → 401. |
| D4 | `TestPair_WrongHMAC` | Valid `ts`, HMAC computed with a different secret → 401. |
| D5 | `TestPair_UnknownDevice` | Unknown `device_id` → 401 (same response code as wrong HMAC). |
| D6 | `TestPair_RePairAfterReset_RevokesOldToken` | Pair once; pair again with a fresh HMAC and `ts > last_pair_ts`; old `device_token` no longer authenticates `/v1/poll`; old bookmarks return 404. |
| D7 | `TestPair_RejectsReplayWithinWindow` | Pair successfully; replay the same exact request body → 409. |
| D8 | `TestPair_RateLimited` | Burst of pair attempts from the same IP exhausts the per-IP bucket. |
| D9 | `TestPair_LogRedaction` | `hmac` field does not appear in zerolog output. |

## Phase E — PWA `/setup` page (~2-3h)

The QR target. Two server-rendered HTML pages:

- `GET /setup?id=WB-...&pair=...` — renders the claim form with the
  device_id visible (so the user can sanity-check the sticker matches).
  Submitting the form does an HTMX POST.
- `POST /setup/claim` (HTMX target) — calls the same claim logic as
  `/v1/devices/claim` (refactor to share the handler), renders the
  success partial with the bookmark URL + WiFi-join instructions.

Why dedicate a PWA page on top of the JSON endpoint: the QR scanner on
the phone opens a URL, not a JSON consumer. The page is the user's
entire onboarding UI for the device.

| Step | Test | Behavior |
|---|---|---|
| E1 | `TestSetup_RendersForm` | GET `/setup?id=WB-x&pair=y` returns 200 with `WB-x` visible in the rendered HTML. |
| E2 | `TestSetup_ClaimHappyPath` | Provision a device; POST `/setup/claim` with valid params; response is the success partial containing the new bookmark URL. |
| E3 | `TestSetup_ClaimAlreadyClaimed_RendersError` | Pre-claim the device; POST `/setup/claim` → 200 with an error partial mentioning reset (HTMX swaps the form area). |
| E4 | `TestSetup_NoQueryParams_RendersInstructions` | GET `/setup` with no params renders a "scan the QR on your device" page rather than a broken form. Defensible fallback if a user types the URL by hand. |
| E5 | `TestSetup_PWAHeaders` | `Referrer-Policy: no-referrer` set; `Cache-Control: no-store` set. Same hardening as `/d/<secret>` per Slice 2.5 Phase C. |

Template lives in `internal/ui/templates/setup.html` + a `setup_result`
partial. Static CSS reuses the dashboard's stylesheet.

## Phase F — firmware AP mode + captive portal (~6-8h)

The biggest single chunk of work in Slice 3. The captive portal is
broken into self-contained pieces so each can be verified incrementally
against a phone.

### F.1 — NVS storage layer (~1h)

New `firmware/src/prefs.cpp` (Arduino `Preferences` API, namespace
`"wakebox"`):

| NVS key | Type | Set by | Read by |
|---|---|---|---|
| `device_id` | string | factory flash (PIO `-D` → `setup()`) | every boot |
| `factory_secret` | string (b64url) | factory flash | pair handshake |
| `wifi_ssid` | string | captive portal | every boot |
| `wifi_pass` | string | captive portal | every boot |
| `device_token` | string (b64url) | pair handshake | every poll |
| `relay_url` | string | factory flash (default `https://wakebox.tech`) | every poll |

`setup()` checks `device_id` first. If empty, the unit was flashed
without the factory `-D` flags — log a loud error and refuse to start.
If `wifi_ssid` is empty, drop into AP mode. If `device_token` is empty,
run pair after Wi-Fi joins.

Refactor `RELAY_URL` / `DEVICE_TOKEN` / `WIFI_*` defines out of
`main.cpp`; read from NVS instead. The compile-time `-D` flags just
seed NVS on first boot.

### F.2 — AP mode + form serving (~2h)

When `wifi_ssid` is empty:
- `WiFi.mode(WIFI_AP)` with SSID derived from device_id
  (`"WakeBox-" + <device_id suffix after "WB-">`, i.e. the full 8 hex
  chars), open network (no password — the captive portal is the auth
  surface).
- `WebServer` on port 80, IP 192.168.4.1.
- `GET /` → setup form (HTML inline, ~1 KB).
- `POST /save` → parse `ssid` + `password` form fields, write to NVS,
  return a "connecting…" page, then `ESP.restart()` after 1s.

### F.3 — DNS hijack (~1h)

`DNSServer` (Arduino built-in) bound to UDP/53, replies with
`192.168.4.1` for every query. Started alongside the WebServer.

### F.4 — Captive portal detection (~2h)

Phones/laptops probe specific URLs to detect captive portals. Catch each
and respond such that the OS opens its captive-portal browser:

| OS | Probe URL | Expected when *not* captive | Our response |
|---|---|---|---|
| iOS / macOS | `/hotspot-detect.html` | 200 with `<HTML>...Success...` | 200 with a small page containing the captive-portal redirect — *not* the success body. Triggers the iOS auto-popup. |
| Android | `/generate_204` | 204 No Content | 302 → `/` (anything other than 204 triggers the popup). |
| Windows | `/connecttest.txt` and `/ncsi.txt` | 200 with specific content | 302 → `/`. |
| Mozilla | `/canonical.html` | 200 with specific content | 302 → `/`. |

All other paths: 302 → `/`. The WebServer's `onNotFound` handler.

### F.5 — STA failover + retry (~1h)

After `POST /save`:
- Persist NVS.
- `WiFi.mode(WIFI_STA)` + `WiFi.begin(ssid, pass)`.
- 30s timeout.
- On success: continue to pair handshake (Phase G).
- On failure: clear `wifi_ssid` from NVS, reboot back into AP mode.
  User retries with the correct password.

> **Implementation amendment (user-approved).** F.5 ships with an extra
> `wifi_ok` NVS flag to distinguish "wrong password" from "router not up yet":
>
> - `wifi_ok` is set the first time the device successfully joins the saved
>   network (i.e. the creds are *proven* good at least once).
> - A 30s join failure clears the saved Wi-Fi creds and drops to AP mode
>   **only if `wifi_ok` is unset** — the wrong-password case, where the user
>   must re-enter creds.
> - Once `wifi_ok` is set, a failed join retries forever instead of clearing
>   creds. This handles power outages where the router boots slower than the
>   ESP32: the device must not strand itself in setup AP mode just because the
>   network wasn't reachable yet at boot.

### F.6 — Reset button (~1h)

`GPIO0` (the on-board BOOT button) held LOW for >10s on a separate
FreeRTOS task → clear `wifi_ssid`, `wifi_pass`, `device_token` from
NVS (factory_secret + device_id survive) → reboot into AP mode.

The next boot re-pairs against the server using the still-known
`factory_secret`. The server's `/v1/devices/pair` handler treats the
incoming HMAC as a re-pair (Phase A test A8/D6): revokes the old
`device_token`, cascades-deletes the old bookmarks, issues a new
`device_token`. The user re-scans the same QR sticker to re-claim,
then bookmarks the new URL.

**Verification (manual):**
- F-V1: Flash a freshly-provisioned unit. Phone discovers `WakeBox-XXXXXXXX`
  SSID. OS shows the "Sign in to Wi-Fi network" prompt automatically.
- F-V2: Captive popup opens to the setup form. Enter Wi-Fi creds. Page
  shows "connecting…". Device reboots, joins home Wi-Fi.
- F-V3: Type wrong Wi-Fi password. Device fails join, reboots back into
  AP mode, captive portal returns.
- F-V4: Hold BOOT 10s on an already-paired device. AP mode returns.
  Re-pair against the same QR succeeds. Old bookmark URL 404s.

## Phase G — firmware pair handshake (~2-3h)

Triggered after Wi-Fi joins, if NVS has no `device_token`.

```
1. NTP sync (already done in current main.cpp's syncTime()).
2. ts = (int64)time(nullptr).
3. Build canonical message: "v1\n" + device_id + "\n" + std::to_string(ts).
4. HMAC-SHA256 using mbedtls_md_hmac (already linked via WiFiClientSecure).
5. Base64url-encode HMAC.
6. POST {device_id, ts, hmac} as JSON to relay_url + "/v1/devices/pair".
7. On 200 with {device_token}: write to NVS, fall through to loop().
8. On 401: log + sleep 60s + retry up to 5x. After 5x: clear NVS user
   state, reboot into AP mode (factory data probably bad / device sold
   on without re-provisioning).
9. On 409 (replay): same as 401 path. Means a captured replay from a
   prior reset is racing us; the server has accepted a different ts.
   Treat as misconfiguration, drop to AP.
10. On 5xx / network error: exponential backoff, infinite retry. The
    server might be down; the device should reconnect when it returns.
```

**Verification (manual):**
- G-V1: Provision a fresh device. Watch `journalctl -u wakebox-relay`
  during the device's first connect — one `/v1/devices/pair 200`
  followed by the first `/v1/poll 204`.
- G-V2: Pair, then trigger reset; the second `/v1/devices/pair`
  succeeds and the old device_token no longer authenticates.
- G-V3: Flash a device with a corrupted `factory_secret` (one char
  swapped). After 5x 401s, device drops back to AP mode.

## Phase H — end-to-end smoke test (~2h, manual)

Repeats Slice 2.5 Phase G, but starting from a freshly-provisioned unit
instead of a hand-flashed one.

| Step | Action |
|---|---|
| H1 | `relay provision-device --label "Slice 3 smoke"` on prod; copy the QR URL + the `pio run` command. |
| H2 | Generate a QR from the URL (any tool, e.g. `qrencode -o /tmp/qr.png`). Print or display on a second screen. |
| H3 | Reflash the test ESP32 with the new factory command from H1. Watch serial: device should boot into AP mode (no Wi-Fi creds yet). |
| H4 | On phone (cellular off, Wi-Fi only): scan the QR; PWA `/setup` page loads. Tap "Claim this device". |
| H5 | Phone displays the new bookmark URL. Bookmark it. |
| H6 | Phone joins the `WakeBox-XXXXXXXX` open AP. OS captive prompt opens automatically. Form appears. Enter home Wi-Fi SSID + password. Tap save. |
| H7 | Phone rejoins home Wi-Fi. Watch device serial: Wi-Fi joins, NTP syncs, `/v1/devices/pair` succeeds, `/v1/poll` starts returning 204. |
| H8 | On phone (now back on cellular to prove off-LAN reach): open the bookmark URL; dashboard loads. Add a target MAC; tap Wake; magic packet hits the home LAN (tcpdump witness). |
| H9 | Reset drill: hold BOOT 10s. Device rebroadcasts AP. Phone scans the same QR — claim now returns 410 (the device was previously claimed). Pair handshake from the device against the still-valid `factory_secret` succeeds and revokes the old bookmark. User claims again by — *wait, this is the open question below.* See `Open decisions §Reset claim semantics`. |

## Definition of done

- `relay provision-device` produces a printable QR URL + a flashable
  `pio run` line; running both gets you a functioning, untrusted unit
  whose only secrets-at-rest in source are placeholders.
- A user who has never touched the codebase can scan the QR, join the
  AP via the OS captive prompt, type a Wi-Fi password, and end up with
  a working bookmark URL in <2 minutes.
- Reset → re-pair flow works end-to-end without any operator
  intervention.
- `make test` green, including all Phase A/C/D/E unit tests and a new
  `TestAcceptance_Slice3_ProvisionToWake` that exercises provision →
  claim → pair → poll → wake through `httptest.NewServer`.
- `journalctl -u wakebox-relay` on prod shows `pair_token` and `hmac`
  fields redacted (or absent) from log output; same standard as
  bookmark-secret redaction in Slice 2.5 Phase B.
- `USAGE.md §Provisioning` rewritten — the manual `create-device` +
  `create-bookmark` + edit-`secrets.h` dance is gone, replaced by the
  one-command `provision-device` runbook.
- `firmware/include/secrets.h.example` reduced to a single `RELAY_URL`
  constant (default `https://wakebox.tech`); per-unit `DEVICE_ID` +
  `FACTORY_SECRET` come in via the `pio run -D` flags printed by
  `provision-device`.
- Old Slice 2 author-flashed unit continues to work without
  reprovisioning (Phase A A1 covers this).

## Open decisions

### `factory_secret` storage: plaintext vs envelope-encrypted

The plan stores `factory_secret` as a plaintext column. The pragmatic
case: HMAC verification needs the secret itself (not a hash), and any
envelope-encryption scheme just relocates the key. For v1 with ≤50
units, a DB-only leak (no env access on the VPS) exposes the ability to
forge a single device's `device_token`, gated by the `paired_at` state
machine — bad, not catastrophic. A combined leak (DB + VPS shell) is
already game-over by virtue of `device_token_hash` exposure.

Mitigation under consideration for v2: envelope-encrypt with a master
key in the systemd `EnvironmentFile=`. Adds one Go dependency
(`crypto/aes` already in stdlib, no net new) and a key-rotation
procedure. Defer until first real customer onboards.

### Reset claim semantics

`Reset wipes user state, QR keeps working` (user-confirmed) means the
same QR has to remain valid after a reset. But `claimed_at IS NULL` is
the gate that lets `/v1/devices/claim` succeed — once set, subsequent
claims return 410.

Two ways to square this:

1. **Pair-reset clears `claimed_at` server-side**: on successful
   re-pair (Phase D D6), the server NULLs out `claimed_at` along with
   cascading bookmark deletion. The user re-scans, hits claim, gets a
   fresh bookmark. Works.
2. **Pair-reset issues a bookmark directly**: the pair handshake
   itself returns `{device_token, bookmark_secret}` on a re-pair (but
   not on first pair). User doesn't need to re-claim; the new bookmark
   is just delivered to the device, which displays it on its (nonexistent)
   screen — doesn't work, the device can't show a URL to the user.

Going with option 1. Phase D D6 will explicitly assert `claimed_at IS
NULL` after a successful re-pair, and Phase E E3 will be removed (the
"already claimed" error path is unreachable in normal use; only
relevant if someone scans a never-reset paired device's QR by mistake).

### NTP-only timestamp source on the firmware

The pair HMAC includes a `ts`. If the device's NTP sync is off by >5min
on the first pair, the request 401s with `stale ts`. The current
`syncTime()` falls through after 15s with a warning. Need to gate the
pair handshake on a successful sync, not just any sync attempt — add
a `syncTime()` return value and refuse to pair until `now > 1700000000`.

### `device_token` length

Currently 32 random bytes → 43-char base64url. Same as bookmark secrets.
No reason to deviate; calling it out to confirm.

### Slice 2 CLI deprecation timing

`create-device` and `create-bookmark` are unchanged in Slice 3 but
become testing-only. Two options:
- Leave in the CLI permanently with a doc note.
- Remove from `USAGE.md`'s primary runbook; keep in code; drop entirely
  in Slice 4 if no tests still call them.

Go with the soft-deprecation: keep in code, demote in docs.

### Captive-portal HTML look-and-feel

Phase F.2 says "form, ~1 KB inline HTML." The current PWA reuses
`internal/ui/templates/*.html`; the captive portal HTML lives on the
firmware (offline by definition — the phone isn't on the internet
when it loads it). Resist the temptation to share templates. Hand-write
the captive HTML, keep it under 2 KB, no JavaScript.
