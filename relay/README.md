# relay

Go server for the WakeBox cloud control plane. Long-poll command delivery to
devices, plus (eventually) auth, device pairing, and the HTMX web UI.

**Slice 1**: in-memory queue, two endpoints (`POST /v1/wake`, `GET /v1/poll`),
hardcoded device ID, no auth, no DB. Just enough to prove the long-poll
architecture.

## Stack

- Go (1.26+) + chi router
- In-memory `*queue.Queue` (per-device buffered channels, 16-deep)
- Stdlib `log` (zerolog comes with Slice 2)

## Layout

```
relay/
├── cmd/relay/main.go           # entrypoint
├── internal/
│   ├── api/                    # chi handlers + acceptance test
│   └── queue/                  # per-device command queue
├── go.mod
└── Makefile
```

## Run

```fish
make test         # all tests, including acceptance via httptest.NewServer
make test-short   # skip acceptance
make run          # boots on :8080
make build        # produces ./relay binary
```

## Endpoints (Slice 1)

| Method | Path | Auth | Purpose |
|---|---|---|---|
| POST | `/v1/wake` | — | Body `{"target":"AA:BB:..."}`. Queues the command for the hardcoded device. Returns 202. |
| GET | `/v1/poll` | — | Long-polls up to 25s. Returns 200 + `{"target":...}` on a wake, or 204 on timeout. |

See [../docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md) for the full target
design (auth, claim flow, OTA, etc. — not yet built).
