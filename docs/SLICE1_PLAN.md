# Slice 1 — minimum viable wake

> **Historical plan.** Preserved as implementation history. Status and future
> promises below reflect this slice, not current product scope. New work follows
> [the DIY roadmap](ROADMAP.md); see [architecture](ARCHITECTURE.md) for current behavior.

> **Status: complete.** End-to-end verified — `curl POST /v1/wake` → relay
> → ESP32 long-poll → magic packet → desktop wakes from suspend. Phase F4
> manual checklist passed.

End-to-end pipe: `curl POST /v1/wake` on the relay → ESP32 long-polling the
relay receives the command → sends WoL magic packet. Hardcoded device, no
auth, no claim flow. Just proving the architecture.

## Scope

**In scope:**

- Go relay with two endpoints: `POST /v1/wake`, `GET /v1/poll` (long-poll)
- In-memory command queue (no DB yet)
- Firmware refactor: drop Telegram, add HTTPS long-poll client
- Hardcoded `device_id`, hardcoded target MAC, plain HTTP (no TLS)
- Local-only run (no domain, no Cloudflare, no email)

**Out of scope (later slices):**

- Auth (magic-link), user accounts, sessions
- Device claim flow, factory secrets, HMAC pairing
- Captive portal in firmware
- TLS / Cloudflare / production deploy
- OTA firmware updates
- Multi-target wake
- SQLite persistence

## Approach: TDD per `docs/GUIDELINES.md`

Strict red-green-refactor. Real implementations over mocks. Tests verify
behavior through public API. Run `make test` after every cycle.

**Honest caveat on firmware**: pure embedded TDD on Arduino C++ is awkward
(Wi-Fi/Serial don't run on host). Slice 1 firmware is small (~50 LOC swap)
and verified manually with serial log + a running relay. If we later need
real firmware tests, extract the long-poll client + JSON shape into a
host-buildable C++ lib.

## Phase A — relay project skeleton (~1h)

| Step | Test | Code |
|---|---|---|
| A1 | `TestSmoke` asserts `Hello() == "ok"` | `go mod init wakebox/relay`, `Makefile` with `test` target, minimum package |
| A2 | One trivial test per dep (chi route → 200, zerolog logs to buffer, koanf loads a string) | Add `chi`, `zerolog`, `koanf`, `modernc.org/sqlite` to `go.mod` |

Result: scaffolding works, `make test` green.

## Phase B — command queue (`internal/queue`) (~2h)

Per-device blocking queue. Real `*queue.Queue` in every test, no mocks.

| Step | Test | Behavior |
|---|---|---|
| B1 | `TestQueue_PushThenWait` | Push, then `Wait` returns the command |
| B2 | `TestQueue_WaitThenPush` | `Wait` in goroutine, push later, assert delivery |
| B3 | `TestQueue_ContextCancellation` | Canceled ctx → `Wait` returns `ctx.Err()` |
| B4 | `TestQueue_MultipleDevicesIsolated` | Push to A, `Wait` for B blocks; push B unblocks B |
| B5 | `TestQueue_FIFO` | Multiple pushes deliver in order |

Implementation sketch (drive from tests, don't write upfront):

```go
package queue

type Command struct{ ID, Type, Target string }
type Queue struct{ /* map[deviceID]chan + mutex */ }
func New() *Queue
func (q *Queue) Push(deviceID string, cmd Command)
func (q *Queue) Wait(ctx context.Context, deviceID string) (Command, error)
```

Result: tested queue. No HTTP yet.

## Phase C — HTTP handlers (`internal/api`) (~3-4h)

Black-box via `httptest`. Real `*queue.Queue`, real `chi.Router`. No mocks.

| Step | Test | Behavior |
|---|---|---|
| C1 | `TestWakeHandler_QueuesCommand` | `POST /v1/wake {target:...}` → 202; `queue.Wait` returns the same command |
| C2 | `TestWakeHandler_RejectsBadJSON` | Malformed body → 400 |
| C3 | `TestPollHandler_ReturnsCommand` | Push, `GET /v1/poll` → 200 + JSON body matches |
| C4 | `TestPollHandler_LongPollUntilCommand` | `GET` in goroutine, push 100ms later, response delivers within window |
| C5 | `TestPollHandler_TimeoutReturns204` | Empty queue + short test timeout → 204 |
| C6 | `TestPollHandler_ClientCancellation` | Cancel client ctx → handler returns cleanly, no leaked goroutine |

Implementation sketch:

```go
func NewRouter(q *queue.Queue, pollTimeout time.Duration) http.Handler
// POST /v1/wake → decode, push, 202
// GET  /v1/poll → ctx with pollTimeout, q.Wait, write JSON or 204
```

Result: HTTP layer tested. Could `curl` it once wired to main.

## Phase D — acceptance test (~1h)

End-to-end through real HTTP — guidelines call this out specifically.

| Step | Test |
|---|---|
| D1 | `TestAcceptance_WakeDeliveredViaPoll`: `httptest.NewServer(NewRouter(...))`, real `POST /v1/wake` from one goroutine, real `GET /v1/poll` from another, assert command flows. Skipped under `-short`. |

Result: black-box proof Slice 1 relay works.

## Phase E — wire to `main` + config (~1-2h)

| Step | Test | Code |
|---|---|---|
| E1 | `TestConfig_LoadsDefaultsAndOverrides` | `internal/config` with koanf chain (`default.toml` → env vars) |
| E2 | manual: `make run` | `cmd/relay/main.go` boots router, listens on configured port |

Manual verification of E2:

```fish
make run                                                                # in one shell
curl -X POST localhost:8080/v1/wake -d '{"target":"AA:BB:CC:DD:EE:FF"}'  # in another
curl localhost:8080/v1/poll                                              # in a third
```

Result: relay binary that runs.

## Phase F — firmware refactor (~1-2 days, manual verification)

| Step | Change |
|---|---|
| F1 | Remove `UniversalTelegramBot` + `WiFiClientSecure` from `platformio.ini`. Strip Telegram code from `src/main.cpp`. Keep WoL + LED state machine intact. |
| F2 | Add `HTTPClient` long-poll loop: `GET <RELAY_URL>/v1/poll` with 25s timeout. On 200 → parse JSON `{type, target}` → fire WoL. On 204 / timeout → loop. |
| F3 | Add `RELAY_URL`, `DEVICE_ID` to `secrets.h` (target MAC stays). |
| F4 | Verify: laptop runs the relay, ESP polls laptop's LAN IP, `curl POST` from another terminal, watch ESP serial + tcpdump for the magic packet. |

## Definition of done

- `cd relay && make test` is green, including the acceptance test
- `make run` starts a relay; `curl` exercises both endpoints
- Firmware (with Telegram code gone) running on ESP32, long-polling local relay
- End-to-end: `curl POST /v1/wake` from laptop → magic packet captured by tcpdump on the desktop within ~1s
- Telegram dependencies fully removed from `firmware/platformio.ini`

## Open decisions during implementation

- **Poll timeout**: 25s is a good default. Configurable via koanf.
- **Queue buffer size**: bounded vs unbounded per device? Defer to during B-phase code.
- **Firmware reconnect on relay 5xx**: exponential backoff or fixed? Defer to F-phase.
- **JSON shape for `/v1/poll` response**: `{type: "wake", target: "AA:BB..."}` to start. Easy to extend later.
