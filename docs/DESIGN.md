# Product design

> **Note**: this is the productized vision. Slice 1 is complete (ESP32 →
> Go relay → magic packet works on the local LAN). Slice 2 adds the
> bookmark-URL PWA. See `SLICE1_PLAN.md` and `SLICE2_PLAN.md` for the
> build progression.

## Vision

**WakeBox** is a €25 device that lets anyone wake their PC, NAS, or home server
from anywhere — without a router app, without a hub, without a tunnel, and
without giving anyone your email.

Plug it in. Scan a QR with your phone. Bookmark the link. Done.

## Why this exists

People have wanted "turn on my home PC from my phone" for 20 years. Today's
options:

| Option | Why it fails |
|---|---|
| Router app WoL | Locked to router brand; needs port forwarding or vendor cloud |
| HomeAssistant + Cloudflare Tunnel | Requires running HA + tunnel + DNS knowledge |
| Tailscale + script | Need an always-on machine to run the script |
| JetKVM (€90) | Out of stock in EU through 2026; overkill for "just turn it on" |
| Smart plug + BIOS auto-on | Hacky; no graceful shutdown; finicky per-motherboard |
| Just leave it on | ~€60/year electricity + heat + fan wear |

There's a real audience that wants a single-purpose, dead-cheap, dead-simple
device. **WakeBox is the smart plug of WoL.**

## What WakeBox does NOT ask for

A real product differentiator: WakeBox requires **no account, no email, no
password, no app install**. The flow is "scan QR → bookmark the URL." The
URL is the credential. If you lose the URL, you hold the reset button on the
device for 10s and re-pair.

| Other smart-home products | WakeBox |
|---|---|
| Email signup before first use | Scan QR, bookmark URL — done |
| App install from app store | Web bookmark / "Add to home screen" |
| Cloud account that follows you forever | No account exists |
| Marketing emails | We have no email of yours to send to |
| "Premium" subscription tier | One-time hardware purchase. No subscription, ever. |

This is intentional and a key part of the brand. It's also why the security
threat model is simpler: there are no user accounts to phish or compromise.
See `SECURITY.md`.

## Personas

### "Minecraft kid"
- 14-19, runs a small game server on their desktop
- Wants friends to wake the server when they want to play
- Doesn't know what a router admin panel is
- €25 is doable from saved allowance
- Sharing with friends = forward the bookmark URL

### "Tinkerer with a NAS"
- 25-45, runs Plex / Jellyfin / Home Assistant on a NAS
- Wants it asleep when unused (electricity, fan noise)
- Comfortable with a phone bookmark; doesn't want yet another app
- Likely buys a second one for the desktop

### "Remote worker"
- Powerful workstation at home, sometimes works from a laptop elsewhere
- Wakes the workstation to RDP/Tailscale into it
- Already has remote-access tooling — just needs reliable wake
- Will tell colleagues if it works well

### "Privacy-conscious user"
- Refuses to give email to single-purpose hardware
- Has been burned by smart-home products selling data or being acquired and EOL'd
- "No account required" is the headline feature
- Will praise the product publicly

### Anti-personas (we don't optimize for)

- **IT pros managing fleets** — they have IPMI / vPro / proper tools
- **Heavy customizers** — Home Assistant exists
- **Multi-user enterprise scenarios** — different product entirely

## User journey

### Unboxing → first wake (target: <2 minutes)

1. Open box. Find WakeBox + USB-C cable + small instruction card.
2. Card: "Plug in. Scan QR. Bookmark the link. Done."
3. Plug WakeBox into any USB-C charger.
4. Red LED on (power), blue LED rapid-blinks (waiting for setup).
5. Scan QR on the bottom → opens `wakebox.io/setup?id=WB-7F3A92&pair=...`.
6. PWA: "Connect your phone to the WakeBox-7F3A92 Wi-Fi network."
7. Captive portal opens automatically. Form: home Wi-Fi SSID + password.
8. WakeBox saves, switches to home Wi-Fi, registers with the relay.
9. PWA shows: "Here's your wake URL — bookmark this or add to home screen:
   `wakebox.io/d/Ab7...XyZ`"
10. User adds to home screen.
11. Tap. PC powers on within seconds.

No login, no email entry, no "create account" friction. The URL on step 9 IS
the access.

### Daily use

- Open the bookmark on phone → see device dashboard
- Tap a target → wake fires → done

### Multi-target (free feature)

- "Add target" form on the dashboard → enter MAC + label ("NAS", "Plex Box", "Workstation")
- Wake screen shows one button per target
- Same WakeBox, multiple PCs

### Sharing access (e.g. with family)

- Either: share the bookmark URL directly (simple, no granularity)
- Or: generate additional bookmark URLs from settings (each independently revocable) — Slice 2.5+

### When something breaks

- Dashboard shows: "Last seen 5 minutes ago" / "Offline since yesterday"
- Troubleshooting card: "Hold reset 10s. Blue LED returns to rapid blink. Re-scan QR."
- Support: `help@wakebox.io` — provide the device ID (`WB-XXXXXX` printed on the bottom). No account lookup needed.

## Hardware design

### Form factor

- ~50 × 30 × 15 mm enclosure (3D-printed for first batch, injection-molded at 1k+)
- USB-C port on one end (power + first-time programming)
- Small recessed reset button (pinhole — cheaper, prevents accidents)
- Two LEDs visible through translucent top:
  - **Red**: always on when powered ("alive")
  - **Blue**: blinks per state machine ("what it's doing")

### Label (bottom)

- QR code → `wakebox.io/setup?id=<DEVICE_ID>&pair=<one-shot-token>`
- Printed: device ID (`WB-7F3A92`), AP SSID (`WakeBox-7F3A92`), serial number
- Compliance marks: CE, WEEE, "Made in EU" (if applicable)

### LED behavior

| State | Pattern | Meaning |
|---|---|---|
| Power on | Red solid | Device has power |
| Connecting Wi-Fi | Blue rapid (5 Hz) | Joining home Wi-Fi |
| Idle / connected | Blue 100ms flash every 2s | Online, polling relay |
| Wake fired | Blue 3 fast flashes (~600ms) | Magic packet sent |
| AP mode (unprovisioned) | Blue slow blink (1 Hz) | Waiting for setup |
| Wi-Fi creds bad | Blue rapid + 2s pause loop | Setup error — re-pair |
| OTA in progress | Blue + red alternating | Updating, do not unplug |

## Pricing & positioning

| SKU | What | Price |
|---|---|---|
| WakeBox single | One device, hand-flashed, plain box | €25 |
| WakeBox two-pack | Two devices (e.g. desktop + NAS) | €45 |
| WakeBox + self-host kit | Device + relay docker-compose link | €30 |

**Comparisons**:
- JetKVM: €90 (when in stock)
- Smart plug + BIOS hack: ~€15 but hacky
- Just leave PC on: ~€60/year extra electricity

WakeBox positions as the **no-account, no-hassle WoL device** — emphasis on
simplicity and privacy over features. We do not compete with JetKVM on
capability; we compete on price, availability, onboarding, and the privacy
story.

## Branding

- **Name**: WakeBox. Domain `wakebox.io` reserved. Trademark search still pending before merch / packaging.
- **Logo**: simple wordmark for v1, no graphic
- **Color**: blue/dark blue (matches LED, generic enough)
- **Voice**: friendly-technical (not "smart home assistant" cutesy, not enterprise-stiff). Marketing copy leans into the no-account/privacy angle.

## Distribution stages

### Stage 1 — beta (50 units)

- Sell on **Tindie** (audience: tinkerers, low certification overhead)
- Hand-pack from home
- Manual customer support via email (low volume)
- Goal: validate demand and gather feedback for v1.5

### Stage 2 — small batch (500 units)

- Contract manufacturer in Shenzhen (BOM drops to ~€4)
- Injection-molded enclosure
- Tindie + Amazon Handmade (skirts harder Amazon EU requirements initially)
- Self-published Shopify (`wakebox.io/shop`)
- Begin CE/FCC paperwork in parallel

### Stage 3 — scale

- Full FCC/CE certification
- Amazon main listings (EU + US)
- Possibly retail (Conrad, Reichelt, distributor-led)

## What v1 must do

- Boot reliably on stable USB power
- Connect to user's Wi-Fi after captive portal setup
- Long-poll relay, send WoL on command
- LED heartbeat reflects network state
- Accept signed OTA firmware updates
- Reset to factory via 10s button hold (invalidates bookmarks server-side)

## What v1 explicitly does NOT do

- User accounts, email signup, passwords, sessions — by design
- Wake schedules / cron-like wake rules
- Wake-on-magic-packet listening (i.e. relay other people's magic packets)
- Status of the target PC (we send wake, we don't ping back)
- LED color customization
- Multiple Wi-Fi networks / failover
- Bluetooth provisioning (captive portal only)
- Voice assistant integration

These are easy to add later if customers ask. Better to ship the core simply
and add scoped features based on real demand than ship a kitchen sink.

## Open product questions

- **Trademark search**: do before any merch/packaging spend. Domain reserved is not the same as trademark cleared.
- **Pre-paired bundles** (e.g. "WakeBox for ASUS Z690"): too much per-SKU complexity. Generic + good docs is right.
- **Subscription model**: no. The €25 device should work forever. The temptation will exist; resisting it is what makes the brand trustworthy.
- **Companion apps for Windows/macOS to push wake from desktop**: probably not — defeats the purpose. PWA covers it.
- **Hardware revision cadence**: target zero. The ESP32-based v1 should be the design that lasts; add features in firmware.
