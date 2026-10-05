# site — WakeBox landing page

**Scope update (2026-09-05):** the active product is bring-your-own ESP32
firmware plus hosted relay access, with a cost-coverage goal and optional
contributions initially. See [product decisions](../docs/DESIGN.md) and the
[DIY roadmap](../docs/ROADMAP.md). The existing template and price setting
below still describe the former €29 hardware product. Updating that copy,
the batch waitlist, and lifetime promises is planned before inviting DIY users;
this documentation update does not change the running site.

A small, standalone Go HTTP server that serves the `wakebox.tech` marketing
page and a launch waitlist. Deliberately **separate from the relay binary** —
different concern, different release cadence, different blast radius — but built
to run on the same VPS behind the same Cloudflare front.

Single page, one CTA pair (join the waitlist · star on GitHub), built for the
former hardware signal check. No analytics, no third-party requests,
no external fonts; the strict CSP and the privacy pitch both depend on that.

## Layout

```
site/
├── main.go              HTTP server: GET /, POST /waitlist, GET /healthz, /_assets/
├── embed.go             //go:embed of templates + static into the binary
├── internal/store/      waitlist SQLite store (email + created_at + source, nothing more)
├── templates/index.html the page (html/template; zero inline scripts/styles)
└── static/
    ├── site.css         design system + page styles (dark, self-hosted fonts)
    ├── site.js          progressive enhancement only (page works without it)
    ├── fonts/           Mona Sans + IBM Plex Mono (woff2, self-hosted)
    └── icons/           brand mark / favicons (shared with the relay)
```

## Run locally

```fish
cd site
go run .                         # http://localhost:8080
```

Override config via flags or env (env shown):

| Env | Flag | Default | Purpose |
|---|---|---|---|
| `WAKEBOX_SITE_ADDR` | `-addr` | `:8080` | listen address |
| `WAKEBOX_SITE_DB` | `-db` | `waitlist.db` | waitlist SQLite path |
| `WAKEBOX_SITE_TLS_CERT` | `-tls-cert` | — | optional; omit behind a TLS-terminating proxy |
| `WAKEBOX_SITE_TLS_KEY` | `-tls-key` | — | optional |
| `WAKEBOX_REPO_URL` | — | `https://github.com/wakebox/wakebox` | "Star on GitHub" target — **placeholder, set before launch** |
| `WAKEBOX_DOMAIN` | — | `wakebox.tech` | rendered in copy |
| `WAKEBOX_SUPPORT_EMAIL` | — | `help@wakebox.tech` | footer mailto |
| `WAKEBOX_PRICE` | — | `€29` | rendered in copy |
| `WAKEBOX_TRUST_CF_IP` | — | unset | when `1`, rate-limit on `CF-Connecting-IP` |

Build a portable binary the same way the relay does:

```fish
CGO_ENABLED=0 go build -o site .
```

`modernc.org/sqlite` is pure Go, so there's no CGO and the binary is portable.

## The waitlist

`POST /waitlist` with form fields `email`, `source`, and a `company` honeypot.

- **Progressive enhancement**: `site.js` submits via `fetch` and shows an inline
  status; with JS blocked, the plain form POST 303-redirects back to
  `/#waitlist` with a `?subscribed=1` / `?err=…` flag the page renders. Both
  paths work.
- **Privacy**: the store keeps `email`, `created_at`, and a coarse `source`
  tag — no IP, no user-agent. (Marketing-list email is separate from the
  no-account product promise; it's the one address we collect, and the one
  email we send.)
- Duplicate signups are idempotent and never reveal membership (no oracle).
- A tiny in-process rate limiter (5/min/IP) backstops Cloudflare.

Inspect signups:

```fish
sqlite3 waitlist.db 'select created_at, source, email from waitlist order by created_at'
```

## Deployment

Runs as its own systemd service on the production VPS — see
`../deploy/wakebox-site.service`. It listens on a **local plain-HTTP port**
(e.g. `127.0.0.1:8080`) and expects something upstream to terminate TLS.

### Apex routing (the one decision to make)

The relay owns the firmware/QR-pinned paths on `wakebox.tech` (`/d/<secret>`,
`/setup`, `/v1/*`), so the marketing page has to live at the **same apex**, at
`/`. Put a path-routing reverse proxy (Caddy/nginx, or Cloudflare) in front and
split:

| Path | → upstream |
|---|---|
| `/`, `/waitlist`, `/_assets/*` | **site** |
| `/d/*`, `/setup*`, `/v1/*`, `/static/*`, `/.well-known/*`, `/healthz` | **relay** |

The site serves its assets under `/_assets/` precisely so it never collides
with the relay's `/static/`. The relay currently binds `:443` directly; moving
TLS termination to a front proxy (and both apps to local ports behind it) is the
clean end state. Until then the site is fine to run on a subdomain (e.g.
`www.` or a staging host) for review.

> **Not yet wired:** there's no CI build/deploy step for the site like
> `relay`'s `deploy/deploy.sh`. Add an analogous `site-linux-amd64` artifact +
> install/restart when this goes live.
