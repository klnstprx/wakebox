# Slice 2.5 — production deployment of the relay

> **Historical deployment record.** Infrastructure statements below describe
> the deployment at the time and have not been reverified in the scope update.
> [The DIY roadmap](ROADMAP.md) supersedes future release priorities and requires
> backups and a restore drill before onboarding external pilot users.

> **Status: shipped 2026-05-21**, except for E5 (deferred) and G8 (deferred).
> Phases 0 / A / B / C / D / E1-E4 / E6 / F1 / G1-G7 complete. The relay
> is live at `https://wakebox.tech`, an ESP32 in the author's home polls
> over TLS, off-LAN cellular taps wake the target. Goal achieved: Slice 3
> (pairing) and Slice 4 (OTA) can now be built against the production URL
> rather than a localhost mock.
>
> **Deferred items (pick up when relevant):**
>
> - **E5** — nightly backup to Hetzner Storage Box (`deploy/backup.sh`
>   exists and round-trip tested; cron + rclone install on the VPS not
>   done). Resume when there's customer data worth backing up or when a
>   stakeholder asks for an RPO commitment.
> - **G8** — Cloudflare origin cert rotation drill. Cert valid until 2041
>   so no urgency; sketch a quarterly calendar item.
> - **F2** — `release.yml` cross-compile + GitHub Releases publish on
>   `v*` tags. Punted to Slice 4 (OTA) per original plan — that's where a
>   tag-driven release pipeline starts genuinely paying for itself.
> - **Mailbox forwarding** for `security@wakebox.tech` — Cloudflare Email
>   Routing configured but DNS records not yet enabled. Required for the
>   "security.txt mailbox real" Definition-of-Done item.

## Headline change

Slice 1 and 2 ran the relay on a laptop on plain HTTP. That's fine for
prototyping the protocol but blocks every later slice:

- **Pairing (Slice 3)** exchanges `factory_secret`-derived HMACs over the
  wire. Building that against `http://192.168.1.18:8080` produces a fake
  flow — there's no CA, no replay protection from TLS, and rewriting it on
  the eve of shipping is a recipe for security regressions.
- **OTA (Slice 4)** delivers signed firmware binaries by URL. The URL has
  to be stable, HTTPS, and trusted by the device's CA bundle.

Slice 2.5 does the deployment work *before* the security-critical slices
land, so they're built against the surface they'll ship on.

## Scope

**In scope:**

- Two small Slice 2 leftovers: a `TestAcceptance_Slice2_PwaWakesViaBookmark`
  acceptance test and a CLI for revoking bookmarks/devices.
- Graceful shutdown on `SIGTERM` (currently absent — SQLite WAL is at risk
  on every restart).
- `/healthz` endpoint that pings the DB.
- Migrate `log.Printf` to `zerolog` per `GUIDELINES.md`. Keep the
  bookmark-secret redaction.
- Application-level rate limits per `SECURITY.md §Mitigations` (per-bookmark
  debounce, per-IP unauth ceiling, per-device wake ceiling).
- Deploy artefacts: `deploy/wakebox-relay.service` (systemd unit),
  `deploy/backup.sh` (SQLite `.backup` → object storage), `security.txt`
  served from `/.well-known/security.txt`.
- VPS + DNS + Cloudflare front-door. Real cert. Document the runbook.
- GitHub Actions CI: `make test` + `go vet` on push and PR.
- A second pass of the Slice 2 manual smoke test, but against the
  production URL — firmware reflashed with `RELAY_URL=https://...`.

**Out of scope (Slice 3+ / later):**

- Pairing flow, factory secrets, captive portal on ESP — that's Slice 3.
- OTA + ECDSA signing — Slice 4.
- Hardware revision, enclosure, LED state machine polish — Slice 5+.
- Multi-region deploy. One VPS in EU is fine for ≤1k units.
- A staging environment alongside production. Add when the userbase
  warrants it; until then, the deploy is small enough to test in place.

## Approach

Phases A–C are TDD per `GUIDELINES.md`: red, green, refactor, real
implementations, `:memory:` SQLite where it applies. Phases D–G are
operational — they're manual checklists with explicit verification steps,
not unit tests, because "Cloudflare is in front of the relay" isn't
something you assert in Go.

## Phase 0 — Slice 2 leftovers (~2h)

These two items were flagged during Slice 2's code review and `USAGE.md`
write-up. They're small, they sit naturally next to the deployment work,
and they unblock honest deployment (no `sqlite3` shell required to revoke
a leaked bookmark in production).

| Step | Test | Behavior |
|---|---|---|
| 0.1 | `TestAcceptance_Slice2_PwaWakesViaBookmark` | `httptest.NewServer` with `NewRouter`; one goroutine acts as the ESP (`/v1/poll` with bearer); another acts as the PWA (`POST /d/<secret>/wake/<id>`); assert the poll returns the queued MAC. Skipped under `-short`. |
| 0.2a | `TestCLI_DeleteBookmark_InvalidatesURL` | Create bookmark, run `delete-bookmark --secret <raw>`; subsequent `GET /d/<secret>` returns 404. |
| 0.2b | `TestCLI_DeleteDevice_CascadesToBookmarksAndTargets` | Create device + bookmark + target, run `delete-device --id WB-…`; all three rows are gone. |
| 0.2c | Update `USAGE.md §"Revoking access"` to use the new CLI; drop the raw-SQL workaround. |

## Phase A — graceful shutdown + `/healthz` (~2h) ✓ complete

Implemented as: new `internal/server` package with `Run(ctx, ln, h,
shutdownTimeout)`; `http.Server.BaseContext` cancels in-flight request
contexts on shutdown so long-poll handlers return 204 promptly instead
of holding shutdown open for their full `pollTimeout`. `runServe` wires
`signal.NotifyContext` for SIGINT/SIGTERM. `/healthz` returns JSON
`{"status":"ok|down"}` based on `store.Ping()`. Smoke-tested: SIGTERM
with an in-flight long-poll exits in 3ms with exit=0, WAL cleanly
checkpointed, curl client receives 204.


Today `runServe` calls `http.ListenAndServe` directly. `SIGTERM` from systemd
or `Ctrl-C` kills the process before `s.Close()` runs, leaving the SQLite
WAL un-checkpointed. We've been lucky so far; we won't be in prod.

| Step | Test | Behavior |
|---|---|---|
| A1 | `TestServe_GracefulShutdown` | Start the relay on a random port in a goroutine; hold an in-flight `/v1/poll` open; send shutdown signal; in-flight request completes cleanly within timeout; new requests get connection refused. |
| A2 | `TestHealthz_OK` | `GET /healthz` returns 200 with `{"status":"ok"}` when DB ping succeeds. |
| A3 | `TestHealthz_DBDown` | Close the store; `GET /healthz` returns 503. |

Implementation sketch:

```go
srv := &http.Server{Addr: *addr, Handler: handler}
go func() { _ = srv.ListenAndServe() }()

sigCh := make(chan os.Signal, 1)
signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
<-sigCh

ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
_ = srv.Shutdown(ctx)
```

`/healthz` skips the auth middleware (mounted directly on the root router)
and just calls `store.Ping()`.

## Phase B — structured logging (zerolog) (~2h) ✓ complete

Implemented as: `cmd/relay/main.go runServe` constructs a single
`zerolog.Logger` (ConsoleWriter when stderr is a TTY via `mattn/go-isatty`,
JSON otherwise) and passes it by value through `api.NewRouter` →
`redactingLogger` (now a closure factory) → the three handler factories
that log render/encode failures → `auth.WithBookmark` for the
TouchBookmark warn. The request-log line is now structured with `method`,
`path` (redacted), `status`, `duration` fields rather than an
unstructured Printf string. CLI subcommand fatals (`create-device`,
`delete-bookmark`, etc.) intentionally stay on stdlib `log.Fatalf` so
users see plain stderr output without JSON wrapping. Smoke-verified:
TTY → coloured key=value lines; non-TTY (stderr piped) → JSON parseable
with `jq`; bookmark secret grep-count in log output = 0.




| Step | Test | Behavior |
|---|---|---|
| B1 | `TestLogger_RedactsBookmarkSecret` | Send a request to `/d/<secret>/...`; capture log output via a `zerolog.Writer` buffer; assert `<secret>` does not appear and `<redacted>` does. |
| B2 | `TestLogger_RecordsRequestFields` | Log line includes method, redacted path, status, duration as structured fields (not interpolated text). |
| B3 | Replace remaining `log.Printf` call sites (`auth.go:64` TouchBookmark warn, `api.go` render errors) with leveled zerolog calls. |

Implementation notes:

- Single `*zerolog.Logger` constructed in `main`, passed to `NewRouter`.
- Format: JSON in production, console-friendly in dev (detect via env var or `os.Stderr.IsTerminal()`).
- Keep the redact rule on `path`. Never log the `Authorization` header
  value or any field that could contain the bookmark secret.

## Phase C — rate limits (~3h) ✓ complete

Implemented as: new `internal/ratelimit` package wrapping
`golang.org/x/time/rate.Limiter` with one shared `map[string]*entry`
keyed by `<scope>:<key>` and a background GC goroutine that prunes
entries idle > `GCMaxIdle`. Three named methods (`AllowBookmarkWake`,
`AllowUnauthIP`, `AllowDeviceWake`) make call sites self-documenting;
each returns `(allowed, retryAfter)` using `ReserveN` +
`CancelAt`-on-deny so denied checks don't consume tokens.
`Limiter.ClientIP(r)` returns the host of `r.RemoteAddr` by default and
honors `CF-Connecting-IP` only when `WAKEBOX_TRUST_CF_IP=1` is set —
default off so a deploy without Cloudflare in front can't be tricked
into bucketing by a spoofed header. `auth.WithBookmark` gained a third
`notFound http.HandlerFunc` param so the `api` package can layer the
unauth-IP bucket on top of bookmark lookups without leaking `ratelimit`
into the `auth` package. `pwaWakeHandler` checks bookmark-wake first
(shorter window catches double-taps without burning the per-device
budget) then device-wake at the top of the handler. 429 responses set
`Retry-After: <seconds-ceiled>`. Production rates come from
`ratelimit.ProductionConfig()` and match `SECURITY.md §Mitigations`:
1 wake/5s/bookmark, 10 req/min/unauthed-IP, 60 wakes/hr/device.
Smoke-verified end-to-end: rapid double-wake → 202 then 429 with
`Retry-After: 5`; 11 bogus URLs → 10 × 404 then 429 with `Retry-After:
6`; with `WAKEBOX_TRUST_CF_IP=1`, requests carrying distinct
`CF-Connecting-IP` headers drain independent buckets; SIGTERM still
exits cleanly with the bookmark secret never appearing in the log.



Three buckets per `SECURITY.md §Mitigations per surface`:

| Step | Test | Behavior |
|---|---|---|
| C1a | `TestRateLimit_BookmarkWakeDebounce` | Two wakes for the same bookmark within 5s: first 202, second 429. |
| C1b | `TestRateLimit_BookmarkWakeDebounce_AfterWindow` | Two wakes 6s apart: both 202. |
| C2a | `TestRateLimit_UnauthIP_BookmarkRoute` | 11 requests in 1 minute against `/d/<bogus>/…` from same IP: first 10 return 404, 11th returns 429. |
| C3a | `TestRateLimit_PerDeviceWake` | 61 wakes for the same device within an hour: 61st returns 429. |

Implementation:

- In-memory token bucket keyed by `(scope, key)`. No Redis — single-node
  relay, restart-on-deploy resets buckets, that's fine at this scale.
- Scope keys:
  - `bookmark-wake:<secret_hash>` — 1 req / 5s
  - `unauth-ip:<ip>` — 10 req / 1 min
  - `device-wake:<device_id>` — 60 req / 1 hour
- Source IP: trust `Cloudflare-Connecting-IP` (set by Cloudflare in front);
  fall back to `RemoteAddr` otherwise. The trust decision is config —
  default off so a misconfigured deploy doesn't accept spoofed headers.
- 429 response body is empty; `Retry-After` header set to bucket-reset
  seconds.

## Phase D — operational artefacts (~2h) ✓ complete

Implemented as: a new top-level `deploy/` directory holding the two
artefacts that get copied to the VPS, plus an embedded
`/.well-known/security.txt` endpoint on the relay. `deploy/wakebox-relay.service`
lifts the `USAGE.md` home-server systemd unit with production-only env
baked in (`WAKEBOX_BASE_URL=https://wakebox.tech`,
`WAKEBOX_TRUST_CF_IP=1`); the hardening block (`NoNewPrivileges`,
`PrivateTmp`, `ProtectSystem=strict`, `ProtectHome`,
`ReadWritePaths=/var/lib/wakebox`) is unchanged. `deploy/backup.sh` is
bash with `set -euo pipefail`, configured via four env vars
(`WAKEBOX_DB`, `WAKEBOX_BACKUP_DIR`, `WAKEBOX_BACKUP_REMOTE`,
`WAKEBOX_BACKUP_RETENTION_DAYS`); it runs `sqlite3 .backup` for a
WAL-safe online snapshot, gzips, optionally `rclone copyto`s to the
configured remote (Hetzner Storage Box via the `[hetzner]` rclone
config on the VPS), and prunes local backups past the retention
window. `relay/internal/api/security.txt` is embedded via `//go:embed`
and served by `securityTxtHandler` mounted at the root router
alongside `/healthz` and `/static/` — unauthenticated, no rate limit,
RFC 9116 compliant with `mailto:security@wakebox.tech` and
`Expires: 2027-05-21T00:00:00Z`. `docs/SECURITY.md §Disclosure policy`
swapped `wakebox.io` → `wakebox.tech` so the doc and the deployed
artefact agree on a single contact. `relay/internal/backup/backup_test.go`
exercises the script end-to-end: insert a sentinel device, run the
script with `WAKEBOX_BACKUP_REMOTE=` (no rclone), gunzip, reopen via
`store.New`, and confirm the device survives the round-trip — skipped
when `bash`/`sqlite3`/`gzip` aren't on PATH. Phase E4 lands the binary
at the prescribed path.

These are files that live in `deploy/` and get copied to the VPS.

| Step | Test | File |
|---|---|---|
| D1 | manual: `systemctl status` works on the VPS | `deploy/wakebox-relay.service` — the systemd unit from `USAGE.md`, with the production paths baked in. |
| D2 | `TestBackup_ProducesRestorableFile` (host-side, integration) | `deploy/backup.sh` — `sqlite3 wakebox.db ".backup /tmp/wakebox.bak"` then `rclone copy` to B2 / S3. Test: run the script against a test DB, restore from the result, assert tables match. |
| D3 | `TestSecurityTxt_ServedAtWellKnown` | `GET /.well-known/security.txt` returns 200 with the documented contact + disclosure window. Content embedded via `//go:embed`. |

The `security.txt` content (per `SECURITY.md §"Disclosure policy"`):

```
Contact: mailto:security@wakebox.tech
Expires: 2027-05-21T00:00:00Z
Preferred-Languages: en
Policy: https://wakebox.tech/security
Hiring: https://wakebox.tech/jobs
```

Refresh the `Expires` date annually as part of routine maintenance.

## Phase E — VPS deployment (~3-4h, manual)

This is a runbook, not a test suite. Each step has a verification command.

| Step | Action | Verification |
|---|---|---|
| E1 | Provision Hetzner **CX23** in `nbg1` (EU), **Debian 13**, SSH key auth only, fail2ban, ufw allowing 22/80/443 only | `ssh wakebox.tech` works, `ss -tlnp` shows nothing on the public interface beyond sshd |
| E2 | DNS: `A wakebox.tech → <VPS IP>` via Cloudflare; proxy-status orange (proxied) | `dig wakebox.tech` resolves to a Cloudflare IP, not the origin |
| E3 | Cloudflare: SSL/TLS mode "Full (strict)"; install a Cloudflare origin certificate on the VPS; configure relay to listen on `:443` with that cert (or terminate TLS at Caddy in front of the relay on `:8080`) | `curl https://wakebox.tech/healthz` returns 200 with a valid cert chain |
| E4 | Create `wakebox` system user; deploy binary to `/usr/local/bin/relay`; install the systemd unit; create `/var/lib/wakebox/` owned by `wakebox:wakebox`; `systemctl enable --now wakebox-relay` | `journalctl -u wakebox-relay -f` shows the startup line; `curl https://wakebox.tech/healthz` still passes |
| E5 | **DEFERRED (2026-05-21)** — backups can wait until product is validated end-to-end. Pick back up after Phase G or whenever real customer data starts landing. Sub-steps when resumed: provision Hetzner Storage Box BX11 (~€3.50/mo) on Hetzner Robot; install rclone on the VPS; `/root/.config/rclone/rclone.conf` with the Storage Box creds; drop `deploy/backup.sh` into `/etc/cron.daily/wakebox-backup`; first manual run; restore-test locally. | A backup object exists in the Storage Box; restoring it locally reproduces the production DB |
| E6 | Cloudflare WAF rule: rate-limit `/d/*` to 60 req/min per IP at the edge (defense in depth on top of the application limits in Phase C) | Stress-test from a single IP; 61st request gets a CF challenge |

Decisions locked in (2026-05-21): **Hetzner CX23** (€3.99/mo, Intel, 2 vCPU / 4 GB / 40 GB NVMe — the post-CX11 cost-optimised line) in `nbg1`, **Debian 13**, **Cloudflare** for DNS + TLS edge, domain **`wakebox.tech`**, backup destination **Hetzner Storage Box BX11** (set in the D-commit, deploy deferred under E5).

Implementation deviation: the plan's E3 row bundled "install origin cert" and "relay listens on :443 with that cert". Done as E3a (install on disk) then E3b folded into E4 (the SSL/TLS-mode flip happened together with the systemd start, avoiding an intermediate "domain broken because nothing serves HTTPS yet" state). Phase D ship had to back-fill TLS support in the relay binary itself (`server.ListenTLS` + `-tls-cert`/`-tls-key` flags + AmbientCapabilities=CAP_NET_BIND_SERVICE on the unit) — Phase D's first cut left the relay HTTP-only on :8080 and the cert unreferenced.

Phase E addendum — origin firewall lockdown (2026-05-21, post-G7): journal showed direct TLS-handshake probes against `204.168.254.9:443` from a single scanner IP (152.32.151.121). Cloudflare's edge rate-limit (E6) doesn't apply to requests that bypass CF, so an attacker who finds the origin IP via Censys / CT-log searches could complete TLS to origin and probe paths at unlimited rate (the app-layer per-IP unauth bucket from Phase C still applies, but the edge bucket doesn't). Mitigation: `deploy/cf-firewall.sh` rewrites the ufw allow-list for `:80`/`:443` to permit Cloudflare's published edge ranges only (`cloudflare.com/ips-v4` + `ips-v6`). Installed as `/etc/cron.weekly/wakebox-cf-firewall` for periodic refresh — CF occasionally adds new ranges. SSH on `:22` stays open to anywhere so we don't lock ourselves out via an upstream CF change. Verification: `curl https://204.168.254.9/healthz` from outside CF times out at the kernel; `curl https://wakebox.tech/healthz` still returns 200.

Phase F deviation: extended the CI workflow with a `build` job that uploads a stripped `linux/amd64` binary as a workflow artifact on green pushes to main. Pair-matches `deploy/deploy.sh` (laptop side), which pulls the artifact via `gh run download`, scps to the VPS, replaces the binary atomically, restarts the unit, and verifies `/healthz` through Cloudflare. Full CD (auto-deploy on tag or merge) deliberately punted — needs an SSH deploy key in GH secrets which isn't worth the credential surface until Slice 4 (OTA) makes a release pipeline genuinely valuable.

## Phase F — CI (~1h)

| Step | File | Behavior |
|---|---|---|
| F1 | `.github/workflows/test.yml` | On push and PR: `go vet ./...`, `make test`, `go build ./...`. Matrix on `ubuntu-latest`, Go 1.26. |
| F2 (later) | `.github/workflows/release.yml` | On tag `v*`: cross-compile `relay` for `linux/amd64` and `linux/arm64`, publish to GitHub Releases. Punt to Slice 3 if not needed yet. |

Result: green CI badge on the repo, no "merged a regression by accident"
class of bug ever again.

## Phase G — production smoke test (~1h, manual)

Repeat the Slice 2 F3 manual verification, but against the deployed relay.

| Step | Action |
|---|---|
| G1 | `RELAY_URL` in `firmware/include/secrets.h` → `https://wakebox.tech` |
| G2 | Reflash firmware; ESP joins Wi-Fi, polls `https://wakebox.tech/v1/poll` over TLS (cert validated against ESP32's built-in CA bundle) |
| G3 | `relay create-device` on the production host; copy the token; reflash |
| G4 | `relay create-bookmark` on the production host; open the URL on phone (off-LAN, e.g. on cellular) — dashboard loads |
| G5 | Add target, tap Wake; tcpdump on home LAN confirms the magic packet broadcast |
| G6 | Verify the production relay log (via `journalctl`) shows the redacted path, structured zerolog JSON, and the 202/200 wake handoff |
| G7 | Drill: `systemctl restart wakebox-relay` while a `/v1/poll` is in flight; verify the request completes cleanly (Phase A) |
| G8 | Drill: simulate cert renewal by rotating the Cloudflare origin cert; relay picks it up on restart |

## Definition of done

- `https://wakebox.tech/healthz` returns 200 over the open internet, with a
  valid cert.
- ESP32 in the author's home polls the production relay over TLS,
  successfully wakes a target via the bookmark URL accessed off-LAN.
- `make test` green, including the Slice 2 acceptance test (0.1) and all
  Slice 2.5 tests.
- `journalctl -u wakebox-relay` shows structured zerolog output with
  bookmark secrets redacted.
- `/etc/cron.daily/wakebox-backup` runs nightly; the most recent backup in
  B2 is `<48h` old and is verifiably restorable.
- `/.well-known/security.txt` published; `security@wakebox.tech` mailbox
  exists and forwards somewhere I read.
- GitHub Actions CI green on main; no PR can land red.
- Application rate limits (C1–C3) demonstrably reject the documented
  ceilings.
- Revocation CLI (`delete-device`, `delete-bookmark`) replaces the raw-SQL
  workaround in `USAGE.md`.
- `USAGE.md §"VPS / public internet"` is rewritten — the "not currently
  supported in a hardened way" disclaimer is gone, replaced by the actual
  runbook.

## Open decisions during implementation

- **Hosting provider**: Hetzner CX11 (Debian, ~€4.50/month) by default.
  Fly.io is reasonable if you want region-free / multi-region later but
  costs more. AWS Lightsail in EU is fine too. Decide before Phase E1.
- **TLS termination**: at Cloudflare's edge with a Cloudflare origin cert
  terminated at the relay process (simplest) vs. Caddy in front of the
  relay (more flexible for headers / multiple sites). Default: terminate
  at the relay; revisit when there's a second site to host on the same VPS.
- **Backup destination**: Backblaze B2 (€5/TB-month, S3 API). S3 if you
  already have AWS. Hetzner Storage Box if you want one provider for
  everything. Defer until Phase D2.
- **Rate-limit storage**: in-memory tokens lose state on restart. Fine for
  v1 — restarts are rare and the buckets are short-lived. Revisit if we
  see repeated abuse patterns.
- **`/healthz` depth**: just DB ping (current plan), or also queue-channel
  liveness, or full self-poll? Start with DB ping; expand only if a real
  incident demands it.
- **Logging destination**: stderr → journald → log forwarder later, or
  ship directly to a hosted log service from day one? Default: stderr/
  journald only. Slice 4+ might add log shipping if OTA debugging needs
  better tooling.
- **Production data class**: are the wake-event entries in the DB personal
  data under GDPR? `SECURITY.md §GDPR` says "deleted after 7 days"; the
  current schema doesn't have a `wake_events` table — Slice 2 commands
  are in-memory only. If/when persistent command history is added (Slice
  4 schema additions in `ARCHITECTURE.md §"Slice 4+ additions"`), the
  7-day retention enforcement lands then, not now.
