# Product design

> **Note**: this is the productized vision. The current code is a Telegram-based
> personal-project prototype that proved the firmware fundamentals. This doc
> describes what we're building toward.

## Vision

**WakeBox** is a €25 device that lets anyone wake their PC, NAS, or home server
from anywhere — without a router app, without a hub, without a tunnel.

Plug it in. Scan a QR with your phone. Pick what you want to wake. Done.

## Why this exists

People have wanted "turn on my home PC from my phone" for 20 years. Today's
options:

| Option | Why it fails | |
|---|---|---|
| Router app WoL | Locked to router brand; needs port forwarding or vendor cloud | |
| HomeAssistant + Cloudflare Tunnel | Requires running HA + tunnel + DNS knowledge | |
| Tailscale + script | Need an always-on machine to run the script | |
| JetKVM (€90) | Out of stock in EU through 2026; overkill for "just turn it on" | |
| Smart plug + BIOS auto-on | Hacky; no graceful shutdown; finicky per-motherboard | |
| Just leave it on | ~€60/year electricity + heat + fan wear | |

There's a real audience that wants a single-purpose, dead-cheap, dead-simple
device. **WakeBox is the smart plug of WoL.**

## Personas

### "Minecraft kid"
- 14-19, runs a small game server on their desktop
- Wants friends to wake the server when they want to play
- Doesn't know what a router admin panel is
- €25 is doable from saved allowance

### "Tinkerer with a NAS"
- 25-45, runs Plex / Jellyfin / Home Assistant on a NAS
- Wants it asleep when unused (electricity, fan noise)
- Comfortable with a phone app, doesn't want to maintain a custom script
- Likely buys a second one for the desktop

### "Remote worker"
- Powerful workstation at home, sometimes works from a laptop elsewhere
- Wakes the workstation to RDP/Tailscale into it
- Already has remote-access tooling — just needs reliable wake
- Will tell colleagues if it works well

### Anti-personas (we don't optimize for)

- **IT pros managing fleets** — they have IPMI / vPro / proper tools
- **Privacy maximalists** — we'll provide a self-host path, but it's not the focus
- **Heavy customizers** — Home Assistant exists

## User journey

### Unboxing → first wake (target: <3 minutes)

1. Open box. Find WakeBox + USB-C cable + small instruction card.
2. Card: "Plug in. Scan QR. Open the link. Follow the steps."
3. Plug WakeBox into any USB-C charger (or PC USB).
4. Red LED on (power), blue LED rapid-blinks (waiting for setup).
5. Scan QR on the bottom → opens `wakebox.io/setup?id=WB-7F3A92`.
6. PWA: "Sign in or create account" (~30s).
7. PWA: "Now connect your phone to the WakeBox-7F3A92 Wi-Fi network."
8. Captive portal opens automatically. Form: home Wi-Fi SSID + password + target MAC.
9. WakeBox saves, switches to home Wi-Fi, registers. Blue LED transitions to slow heartbeat.
10. PWA reconnects (cellular or home Wi-Fi), shows "WakeBox online ✓" with big "Wake desktop" button.
11. Tap. PC powers on within seconds.

### Daily use

- Open PWA from home screen
- See list of WakeBoxes (most users: 1)
- Tap the target name → "Wake" → done

### Multi-target (free feature)

- Settings → Add target → enter MAC + label ("NAS", "Plex Box", "Workstation")
- Wake screen shows one button per target
- Same hardware, multiple PCs

### When something breaks

- Status shown per device: "Last seen 5 minutes ago" / "Offline since yesterday"
- Troubleshooting card: "Hold reset 10s, blue LED returns to rapid blink, redo setup"
- Email support: `help@wakebox.io`, target 24h response

## Hardware design

### Form factor

- ~50 × 30 × 15 mm enclosure (3D-printed for first batch, injection-molded at 1k+)
- USB-C port on one end (power + first-time programming)
- Small recessed reset button (pinhole — cheaper, prevents accidents)
- Two LEDs visible through translucent top:
  - **Red**: always on when powered ("alive")
  - **Blue**: blinks per state machine ("what it's doing")

### Label (bottom)

- QR code → `wakebox.io/setup?id=<DEVICE_ID>`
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

WakeBox positions as the **no-hassle WoL device** — emphasis on simplicity over
features. We do not compete with JetKVM on capability; we compete on price,
availability, and onboarding.

## Branding

- **Name**: WakeBox. Domain `wakebox.io` reserved. Trademark search still pending before merch / packaging.
- **Logo**: simple wordmark for v1, no graphic
- **Color**: blue/dark blue (matches LED, generic enough)
- **Voice**: friendly-technical (not "smart home assistant" cutesy, not enterprise-stiff)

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
- OTA accept signed firmware updates
- Reset to factory via 10s button hold

## What v1 explicitly does NOT do

- Multiple users per device (single-owner only)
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
