# Slice 2 — bookmark-URL auth, SQLite, HTMX PWA

> **Historical plan.** The core bookmark/SQLite/dashboard implementation is now
> present; the original status below was not maintained. New work follows
> [the DIY roadmap](ROADMAP.md); see [architecture](ARCHITECTURE.md) for current behavior.

> **Status: not started.** Goal: replace `curl POST /v1/wake` with a real
> PWA you'd actually use daily, while keeping the architecture moving toward
> production. No email, no accounts.

## Headline change vs the original architecture

After discussion, we're rejecting the email-magic-link model in favor of
**bookmark-URL auth**: the URL itself is the credential. The user scans a
QR (or types a one-shot pairing code) and gets a bookmarkable URL like
`wakebox.tech/d/<32-byte-secret>`. That URL is their access. No signup, no
email, no password.

Why: it's better for privacy (relay never knows who you are), simpler to
build, and a real product differentiator vs every other smart-home device
that demands your email.

The docs (`ARCHITECTURE.md`, `SECURITY.md`, `DESIGN.md`) describe the
older email-based design and need updating before code starts. That's
Phase 0.

## Scope

**In scope:**

- SQLite persistence (replaces in-memory hardcoded device-1)
- Bearer-token auth for firmware → relay
- Bookmark-URL auth for PWA → relay
- HTMX-rendered PWA: device dashboard, wake button(s), targets management
- CLI subcommand on the relay to seed a device + generate a bookmark URL
- Firmware sends `Authorization: Bearer <token>` on `/v1/poll`
- Migration to SQLite without breaking the Slice 1 end-to-end flow

**Out of scope (Slice 3+):**

- Real device claim flow (requires firmware-side factory secrets + pairing tokens)
- Captive portal on firmware for Wi-Fi setup
- OTA firmware updates
- Multiple bookmark URLs per device ("share with family") — schema supports it; UI doesn't expose it yet
- Production deployment (TLS, Cloudflare, real domain)
- PWA manifest + service worker (no "install to home screen" yet)

## Approach: TDD per `docs/GUIDELINES.md`

Same as Slice 1: red-green-refactor, real implementations over mocks,
SQLite tests against `:memory:` databases, acceptance test through real
HTTP.

## Phase 0 — sync docs to URL-based model (~1-2h)

Before code. Update existing docs so the source of truth matches what
we're building.

| Doc | Change |
|---|---|
| `ARCHITECTURE.md` | Drop magic-link / users / sessions / email sections. Add bookmark-URL auth flow + new DB schema (devices, bookmarks, targets). Update endpoint table. |
| `SECURITY.md` | Replace "PWA / user accounts" section with "PWA / bookmark URLs." Update threat model (URL theft vs email account theft). Update GDPR notes — way less personal data to worry about. |
| `DESIGN.md` | Update onboarding journey (no signup step; QR → bookmark). Lean into "no email" as a differentiator. |

Result: docs match the design we're committing to.

## Phase A — SQLite store (`internal/store`) (~3-4h)

Hand-rolled queries + migrations (stdlib-first per guidelines). Use
`:memory:` databases in tests for speed + isolation.

**Migration mechanism**:

- `migrations/001_init.sql` etc. — version-numbered SQL files
- `schema_migrations` table tracks applied versions
- Apply pending on startup
- ~50 LOC of Go to coordinate

**Schema (001_init.sql)**:

```sql
CREATE TABLE devices (
    id                  TEXT PRIMARY KEY,
    device_token_hash   TEXT NOT NULL UNIQUE,
    label               TEXT,
    created_at          DATETIME NOT NULL,
    last_seen           DATETIME
);

CREATE TABLE bookmarks (
    secret_hash         TEXT PRIMARY KEY,
    device_id           TEXT NOT NULL REFERENCES devices(id),
    label               TEXT,
    created_at          DATETIME NOT NULL,
    last_used_at        DATETIME
);

CREATE TABLE targets (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id           TEXT NOT NULL REFERENCES devices(id),
    label               TEXT NOT NULL,
    mac                 TEXT NOT NULL,
    created_at          DATETIME NOT NULL
);
```

**Test steps:**

| Step | Test | Behavior |
|---|---|---|
| A1 | `TestStore_OpensInMemory` | `store.New(":memory:")` succeeds, `Ping` works |
| A2 | `TestStore_MigrationsApplied` | After open, querying `devices` table doesn't error (proves migration ran) |
| A3 | `TestDevices_InsertAndGetByID` | Insert a device, get it back |
| A4 | `TestDevices_GetByTokenHash` | Look up a device by hashed firmware token |
| A5 | `TestBookmarks_InsertAndGetBySecretHash` | Insert + lookup |
| A6 | `TestTargets_ListByDevice` | Multiple targets per device, list them in insertion order |
| A7 | `TestTargets_DeleteByID` | Remove a target, gone from list |

Implementation sketch:

```go
package store

type Store struct{ db *sql.DB }

func New(dsn string) (*Store, error)
func (s *Store) Ping() error
func (s *Store) Close() error

type Device struct{ ID, Label string; CreatedAt, LastSeen time.Time }
func (s *Store) InsertDevice(...) error
func (s *Store) GetDeviceByID(id string) (Device, error)
func (s *Store) GetDeviceByTokenHash(hash string) (Device, error)
// similar for Bookmarks, Targets
```

## Phase B — auth middleware (`internal/auth`) (~2h)

Two middlewares: one for firmware (bearer token), one for PWA (bookmark
in URL path). Both attach the resolved device ID to `r.Context()` for
downstream handlers.

| Step | Test | Behavior |
|---|---|---|
| B1 | `TestBearerAuth_AcceptsValidToken` | `Authorization: Bearer X` where X is known → handler runs, device-id in ctx |
| B2 | `TestBearerAuth_Rejects` | Missing/wrong header → 401, handler not run |
| B3 | `TestBookmarkAuth_AcceptsValidSecret` | `/d/<known-secret>/...` → handler runs, device-id in ctx |
| B4 | `TestBookmarkAuth_Rejects` | Unknown secret → 404 (don't leak existence) |
| B5 | `TestBookmarkAuth_UpdatesLastUsed` | Successful auth bumps `bookmarks.last_used_at` |

## Phase C — endpoint refactor + new endpoints (~3h)

Existing endpoints need updating; new endpoints added for the PWA.

**Refactor:**

| Step | Test | Change |
|---|---|---|
| C1 | `TestPollHandler_RequiresBearer` | `/v1/poll` now needs `Authorization: Bearer X`. No header → 401. |
| C2 | `TestPollHandler_BindsToDevice` | Bearer auth resolves device-id; `q.Wait` uses that ID, not the hardcoded one |

**New (PWA-facing):**

| Step | Test | Behavior |
|---|---|---|
| C3 | `TestPwaWakeHandler_QueuesForBookmarkDevice` | `POST /d/<secret>/wake target_id=N` → queues `{target: <mac>}` for the bookmark's device |
| C4 | `TestPwaTargetsList_RendersFromStore` | `GET /d/<secret>` returns HTML containing all configured targets |
| C5 | `TestPwaTargetsAdd` | `POST /d/<secret>/targets` adds a target, response shows it |
| C6 | `TestPwaTargetsDelete` | `DELETE /d/<secret>/targets/<id>` removes it |

## Phase D — HTMX templates + minimal CSS (~3-4h)

Server-rendered HTML; HTMX for interactivity. No npm, no SPA build.

**Layout:**

```
relay/internal/ui/
├── ui.go                 # template loading + render helpers
├── templates/
│   ├── base.html         # layout, header, CSS link
│   ├── dashboard.html    # the main page at /d/<secret>
│   └── targets_row.html  # HTMX-swappable target row
└── static/
    ├── style.css         # hand-rolled, ~80 lines
    └── htmx.min.js       # vendored, no CDN
```

**Pages:**

- `/d/<secret>` (dashboard):
  - Device label (e.g. "Living Room")
  - Status (online / last seen X ago)
  - List of targets, each with a label + Wake button + delete button
  - "Add target" form (label + MAC inputs)

Tests are minimal (most rendering is verified by Phase C tests asserting
on response body). One manual verification step at the end of Phase D
just to confirm the page is usable in a real browser.

## Phase E — CLI subcommand to seed a device (~1h)

The relay binary gains a subcommand. Default is still `serve`.

```fish
relay serve                                    # the default (matches today)
relay create-device --label "Living Room"      # prints device_id + firmware token
relay create-bookmark --device-id <id>         # prints bookmark URL
```

| Step | Test | Behavior |
|---|---|---|
| E1 | `TestCLI_CreateDevice_PersistsAndReturnsToken` | Call function against in-memory store → device row exists, token returned can auth |
| E2 | `TestCLI_CreateBookmark_PersistsAndReturnsSecret` | Same shape for bookmarks |

Subcommand dispatch test (E0): simple `if os.Args[1] == "create-device"` —
no need for cobra/urfave-cli at this scale.

## Phase F — firmware adds Authorization header (~1h, manual)

| Step | Change |
|---|---|
| F1 | Add `DEVICE_TOKEN` to `secrets.h.example` and `secrets.h` |
| F2 | Set `Authorization: Bearer <DEVICE_TOKEN>` on `pollRelay`'s `HTTPClient` |
| F3 | Manual verification: laptop runs `relay create-device`, copy token to `secrets.h`, reflash, observe successful poll. Then `relay create-bookmark`, open URL in browser, wake works. |

## Phase G — wire-up + acceptance test (~1-2h)

| Step | Test |
|---|---|
| G1 | Update `cmd/relay/main.go` — wire `Store`, register PWA routes + auth middleware, embed static + templates with `//go:embed` |
| G2 | `TestAcceptance_Slice2_PwaWakesViaBookmark` — `httptest.NewServer` with seeded store; firmware-equivalent client polls with bearer; PWA-equivalent client POSTs `/d/<secret>/wake`; assert flow |

## Definition of done

- `make test` green on relay, including the new Slice 2 acceptance test
- `relay create-device` + `relay create-bookmark` work end-to-end
- Firmware reflashed with bearer token; long-polls successfully
- Open the bookmark URL in a real browser → see device dashboard → tap Wake → magic packet fires → desktop wakes from suspend
- Docs match the implemented design (Phase 0)
- Slice 1's in-memory hardcoded `device-1` model is gone; everything goes through SQLite

## Open decisions during implementation

- **Subcommand framework**: bare `os.Args` switch for Slice 2, or cobra? Bare unless we hit 5+ subcommands.
- **CSS framework**: hand-rolled for Slice 2 (~80 LOC). Pico.css later if we want polish on cheap.
- **HTMX version**: pin to a specific minor (e.g. 1.9.x). Don't track latest.
- **Bookmark URL bytes**: 32 random bytes → 43 chars of base64url. Adjustable if we want shorter for aesthetics.
- **Migration tool**: hand-rolled or `goose`? Hand-rolled — ~50 LOC and zero deps. Revisit if migrations get complex.
- **Last-seen update path**: every `/v1/poll` request, or rate-limited? Every request is fine at this scale.
