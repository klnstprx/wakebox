# Product design

> **Note**: this is the productized vision. Slice 1 is complete (ESP32 →
> Go relay → magic packet works on the local LAN). Slice 2 adds the
> bookmark-URL PWA. See `SLICE1_PLAN.md` and `SLICE2_PLAN.md` for the
> build progression.

## Vision

**WakeBox** is a €29 device that lets anyone wake their PC, NAS, or home server
from anywhere — without a router app, without a hub, without a tunnel, and
without giving anyone your email.

Plug it in. Scan a QR with your phone. Bookmark the link. Done.

## Why this exists

People have wanted "turn on my home PC from my phone" for 20 years. Today's
options:

| Option | Where it falls short |
|---|---|
| Router app WoL | Locked to router brand; needs port forwarding or vendor cloud |
| HomeAssistant + Cloudflare Tunnel | Requires running HA + tunnel + DNS knowledge |
| Tailscale + script | Needs an always-on machine to run the script |
| ESPHome `wake_on_lan` (~€5 DIY) | Free if your evenings are. Needs a flashed board, YAML, and remote access (usually HA) on top |
| JetKVM (€90) | Out of stock in EU through 2026; overkill for "just turn it on" |
| NanoKVM (~€30) | The closest competitor: full KVM + ATX power control at our price. But it wires into one PC's case, onboarding is nowhere near 2 minutes, and its security/QA track record alarms exactly the buyers we want |
| Smart plug + BIOS auto-on | Hacky; no graceful shutdown; finicky per-motherboard |
| Just leave it on | ~€60/year electricity + heat + fan wear |

Honest framing: not all of these "fail" — NanoKVM and the DIY route are real
competition for the same buyer. We do not win on capability or raw price; we
win on **onboarding** (2 minutes, no case opened, no YAML), **placement** (any
USB charger on the LAN, wakes every machine on it rather than one), and the
**no-account story**. Every public thread about WakeBox will contain "you can
do this with a €5 ESP32" — the answer is yes, and people buy pre-flashed
Tasmota plugs anyway. The product is the two minutes, not the transistor count.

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

## The longevity promise (open source + self-hosting)

"No subscription, ever" plus a cloud relay is a contradiction unless resolved
explicitly: every wake flows through `wakebox.tech` forever, funded by a
one-time €29. That is the exact pattern privacy-conscious buyers have learned
to distrust — a relay-dependent device with no recurring revenue reads as a
countdown timer to "acquired and EOL'd".

Resolution — a launch commitment, not a roadmap item:

- **Relay and firmware are open source** (permissive license), published
  *before* the first launch post. It changes the reception from
  "cloud-tethered gadget" to "honest hardware", and it is the strongest
  answer to the inevitable "€5 ESP32" comment.
- **Self-hosting is first-class and free**: `docker compose up`, point the
  device at your own relay URL (already an NVS setting), done. Documented in
  the repo, not sold as a SKU.
- The hosted relay at `wakebox.tech` is the default convenience, not lock-in.
  If WakeBox-the-business ever stops, every shipped unit keeps working.

Cost reality: long-polling ESP32s are nearly free to serve — one small VPS
handles thousands of devices. The relay is funded from unit margin (see
Pricing). The risk this section addresses is *perceived dependency*, not
infrastructure cost.

## Personas

### "Minecraft kid"
- 14-19, runs a small game server on their desktop
- Wants friends to wake the server when they want to play
- Doesn't know what a router admin panel is
- €29 is doable from saved allowance
- Sharing with friends = forward the bookmark URL

### "Tinkerer with a NAS"
- 25-45, runs Plex / Jellyfin / Home Assistant on a NAS
- Wants it asleep when unused (electricity, fan noise)
- Comfortable with a phone bookmark; doesn't want yet another app
- One unit covers NAS + desktop + everything else on the LAN (multi-target);
  buys a second only for a second location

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

### Persona ranking

Who we actually optimize for: the **Minecraft kid** and the **tinkerer** are
the core — the kid's "friends wake the server via a shared URL" is a use case
nothing else serves this simply, and the tinkerer's multi-machine LAN shows
off whole-LAN coverage from one unit. The **remote worker** is the weakest fit: anyone with Tailscale and a single always-on
device at home already has free WoL. Treat that persona as upside, not a
pillar of the forecast. The **privacy-conscious user** is less a buyer
segment than the amplifier — they write the posts the other three read.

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
5. Scan QR on the bottom → opens `wakebox.tech/setup?id=WB-7f3a92c1&pair=...`.
6. PWA: "Connect your phone to the WakeBox-7f3a92c1 Wi-Fi network."
7. Captive portal opens automatically. Form: home Wi-Fi SSID + password.
8. WakeBox saves, switches to home Wi-Fi, registers with the relay.
9. PWA shows: "Here's your wake URL — bookmark this or add to home screen:
   `wakebox.tech/d/Ab7...XyZ`"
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
- Support: `help@wakebox.tech` — provide the device ID (`WB-XXXXXXXX` printed on the bottom). No account lookup needed.

## Hardware design

### Form factor

- ~50 × 30 × 15 mm enclosure (3D-printed for first batch, injection-molded at 1k+)
- USB-C port on one end (power + first-time programming)
- Small recessed reset button (pinhole — cheaper, prevents accidents)
- Two LEDs visible through translucent top:
  - **Red**: always on when powered ("alive")
  - **Blue**: blinks per state machine ("what it's doing")

### Label (bottom)

- QR code → `wakebox.tech/setup?id=<DEVICE_ID>&pair=<one-shot-token>`
- Printed: device ID (`WB-7f3a92c1`), AP SSID (`WakeBox-7f3a92c1`), serial number
- Compliance marks: CE, WEEE, "Made in EU" (if applicable)

### LED behavior

| State | Pattern | Meaning |
|---|---|---|
| Power on | Red solid | Device has power |
| Connecting Wi-Fi | Blue rapid (5 Hz) | Joining home Wi-Fi |
| Idle / connected | Blue 100ms flash every 2s | Online, polling relay |
| Wake fired | Blue 3 fast flashes (~600ms) | Magic packet sent |
| AP mode / setup needed | Blue slow blink (1 Hz) | Durable "needs setup" signal — join the AP and enter Wi-Fi creds |
| Wi-Fi creds bad | Blue rapid + 2s pause loop (~3s transient) | Wrong password — shown briefly before rebooting into AP mode |
| Unprovisioned / fatal | Blue 3 fast flashes + 1s pause, repeating | device_id or factory_secret missing after factory flash — reflash via `provision-device` |
| OTA in progress | Blue + red alternating | Updating, do not unplug |

## Pricing & positioning

| SKU | What | Price |
|---|---|---|
| WakeBox | One device, plain box | €29 |

One SKU. A single WakeBox wakes *every* machine on its LAN (multi-target is
a free dashboard feature), so there is no "one per PC" upsell — and we should
never imply one. A second unit only makes sense for a second *location*
(parents' house, office), which is just "buy another one", not a bundle.

Self-hosting is not a SKU either — the relay is open source and free (see
"The longevity promise"). It's a reason to buy, not a thing to sell.

Why €29 and not €25: nobody cross-shopping a €90 JetKVM balks at €29, and at
small volumes the extra €4 *is* a large share of the margin — it funds the
relay forever, the WEEE/RED fixed costs, and support time.

**Comparisons**:
- JetKVM: €90 (when in stock)
- NanoKVM: ~€30 (more capable, but per-PC, in-case wiring, weak trust story)
- Smart plug + BIOS hack: ~€15 but hacky
- Just leave PC on: ~€60/year extra electricity

WakeBox positions as the **no-account, no-hassle WoL device** — emphasis on
onboarding simplicity, privacy, and longevity (open source, self-hostable)
over features. We do not compete with the KVMs on capability, and we don't
claim to compete on price — NanoKVM matches it. We compete on the two-minute
setup, whole-LAN coverage from one unit, and the trust story.

## Business expectations (honest ceiling)

This is a niche craft business, not a venture-scale company — plan and spend
accordingly.

- Contribution per unit at €29: roughly €10–14 after landed cost, VAT,
  marketplace/payment fees, packaging, and support time (small-batch numbers).
- Realistic outcomes: Tindie-class products sell dozens to hundreds; a strong
  HN/Reddit launch occasionally pushes one into the low thousands. A *great*
  year is ~2,000 units ≈ €20–25k contribution, against founder time plus the
  compliance fixed costs below.
- Decision rule: every distribution stage gates the next on a measured
  signal. No Shenzhen spend on hope.

## Branding

- **Name**: WakeBox. Domain `wakebox.tech` registered and live (`.io` was unavailable). Trademark search still pending before merch / packaging.
- **Logo**: simple wordmark for v1, no graphic
- **Color**: blue/dark blue (matches LED, generic enough)
- **Voice**: friendly-technical (not "smart home assistant" cutesy, not enterprise-stiff). Marketing copy leans into the no-account/privacy angle.

## Distribution stages

Each stage gates the next on a measured signal, not enthusiasm.

### Stage 0 — signal check (€0 hardware)

- Open-source the relay + firmware repos (see "The longevity promise").
- Landing page with a real demo video + "notify me / preorder interest"
  button.
- Launch posts: Show HN, r/selfhosted, r/homelab — lead with no-account +
  self-hostable, not with WoL mechanics.
- **Gate to Stage 1**: meaningful click→signup conversion, and comment
  threads that argue about price rather than purpose.

### Stage 1 — beta (50 units)

- Sell on **Tindie** (audience: tinkerers, low certification overhead)
- Hand-pack from home; manual email support (low volume)
- Goal: validate the 2-minute onboarding with strangers, gather v1.5 feedback
- **Compliance reality**: a Wi-Fi device sold in the EU needs RED conformity
  (a pre-certified ESP32 *module* carries most of the radio burden, but the
  end product still needs assessment) plus per-country WEEE registration with
  real fixed costs (Germany alone: hundreds of €/year). At 50 hobbyist units
  on Tindie this is commonly finessed; treat it as a Stage 2 *prerequisite*,
  not a Stage 3 afterthought, and budget it now.
- **Gate to Stage 2**: the 50 sell through without paid promotion, support
  load per unit is sane, and the Stage 0 interest list keeps growing.

### Stage 2 — small batch (500 units)

- Contract manufacturer in Shenzhen (BOM drops to ~€4)
- Injection-molded enclosure
- Tindie + self-published Shopify (`wakebox.tech/shop`); Amazon only once
  compliance paperwork is actually complete
- RED/CE + WEEE done *before* this batch ships; begin FCC (US) in parallel

### Stage 3 — scale

- Full FCC certification for US sales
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
- **Subscription model**: no. The €29 device should work forever. The temptation will exist; resisting it is what makes the brand trustworthy. Backed concretely by the open-source/self-host commitment ("The longevity promise").
- **Companion apps for Windows/macOS to push wake from desktop**: probably not — defeats the purpose. PWA covers it.
- **Hardware revision cadence**: target zero. The ESP32-based v1 should be the design that lasts; add features in firmware.
- **When to open-source** (resolved): before the Stage 0 launch posts. It is the strongest answer to both the EOL objection and the inevitable "€5 ESP32" comment.
- **Pricing** (resolved): €29, single SKU. Revisit only with Stage 1 sell-through data.
