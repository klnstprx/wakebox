# Product design

Updated: 2026-09-05. This is the current product scope; it supersedes the
manufactured-device business in the historical slice plans.

## Purpose

WakeBox lets people wake computers from anywhere using an ESP32 they already
own or buy themselves. WakeBox supplies firmware, a web dashboard, and a hosted
relay. Users can also run their own relay.

The project does not need to make a profit. Its financial goal is to cover
recurring service costs while keeping maintenance manageable.

**Product promise:** bring an ESP32, set it up on your home network, and save
a link that wakes your computers.

## Decisions

| Topic | Decision |
|---|---|
| Hardware | Users supply and flash a supported ESP32. No manufacturing, stock, packaging, or shipping. |
| Hosted service | The service is access to the relay and its web dashboard. |
| Sustainability | Aim to cover hosting and other recurring service expenses; profit and unit sales are not success criteria. |
| Initial funding approach | Free hosted access with optional contributions. Review against actual costs; no billing or entitlement system in the first release. |
| Self-hosting | Free, documented alternative using the same firmware and relay protocol. |
| Licensing | Publish firmware and relay under a permissive open-source license. License selection and addition remain release work. |
| Access | Keep bookmark URLs and no required product account, email, password, or app-store install. |
| Local endpoint | ESP32 remains required for the supported journey. Desktop daemons and other software endpoints are outside this plan. |
| Updates | Start with documented USB updates. Remote updates require a separate authenticated-update design and are deferred. |

The funding approach is the initial operating plan, not a promise of free
hosting forever. No price, payment provider, lifetime access, or uptime
guarantee is committed. If contributions fall short, review a modest relay fee
or a smaller hosted offering before adding billing complexity. A contribution
provider's data collection must be explained separately from product access.

## Who this is for

- People with a spare ESP32 who want a simple remote wake button.
- Home-server and game-server owners who want to wake a machine on demand.
- Tinkerers comfortable enabling WoL and flashing a documented board, but
  who would prefer not to operate an internet-facing relay.

Friends waking a shared game server remains a useful use case. Initially,
sharing the dashboard shares management access too; target-specific,
wake-only links are a later enhancement, not an existing permission model.

## User journey to build

1. Check the supported-board list and the target's WoL prerequisites.
2. Flash a published generic image over USB. Browser flashing is the preferred
   convenience path; retain a documented command-line fallback.
3. Configure Wi-Fi locally and choose the hosted relay or a self-hosted HTTPS
   relay. Wi-Fi credentials stay on the device.
4. Register and claim the board through a self-service flow. No maintainer CLI
   command, preprinted QR label, or per-device firmware build is required.
5. Save the private dashboard link or add it to the home screen.
6. Add a target MAC address and label; test waking it from another network.

The registration protocol, browser installer, and generic image are implemented.
See [USAGE.md](USAGE.md) for the flow and the physical verification status.

## Honest boundaries

- The ESP32 needs continuous power and network access on the target's LAN
  broadcast domain. A USB port that switches off with the target cannot keep
  the ESP32 available to wake it.
- The current configuration uses 2.4 GHz Wi-Fi. Support starts with explicitly
  tested board models; the `esp32dev` target does not prove all variants work.
- Users must enable WoL and find the target MAC. The first release documents
  this; automatic discovery is not required.
- Presence describes the ESP32. Relay handoff does not confirm that the target
  received a magic packet or finished booting.
- Setup time depends on flashing and target configuration. Drop the universal
  two-minute promise; measure onboarding with new users.
- Self-hosting requires reachable HTTPS trusted by the firmware. A configurable
  URL alone does not establish certificate compatibility.

## First public DIY release

A new user can flash a listed board, configure it, register without operator
help, save a dashboard, and wake a compatible target from outside the home
network. They can recover access, update over USB, and move to a self-hosted
relay using documented steps. The hosted relay has bounded enrollment,
working backups, and a tested restore procedure before external users join.

See [ROADMAP.md](ROADMAP.md) for ordered work and completion criteria.

## Outside this release

- Device sales, enclosures, manufacturing, factory labels, shipping, hardware
  margins, and sales-volume milestones.
- Mandatory payments, subscriptions, paid tiers, and customer accounts.
- Software agents, native apps, remote desktop, arbitrary LAN commands,
  fleet management, and general smart-home automation.
- Remote firmware updates, schedules, automatic target discovery, verified
  target power status, and scoped sharing links.

## Operating and evaluating the project

Start with a small DIY pilot. Record setup failures, successful off-LAN wakes,
repeat use reported by participants, and support time. Collect feedback
voluntarily rather than adding account or behavioral tracking.

Keep a monthly record of hosting, backups, domain costs allocated per month,
and net contributions after provider fees. Hosting coverage and manageable
maintenance matter more than registration counts or revenue. Set hosted
capacity limits from measured usage and available budget.

Before inviting users, replace the landing page's €29 purchase, first-batch
waitlist, shipping, and “no subscription, ever” language. Explain required
hardware, the available setup flow, funding, and self-hosting. Review existing
waitlist consent before repurposing that list.

## Why the scope changed

The previous plan was a €29 manufactured device whose margin would fund
hosting. That introduced manufacturing, fulfillment, and support work beyond
what the maintainer wants from this project. Firmware and relay access preserve
the useful wake flow while users supply their own inexpensive hardware.
The goal is a useful, sustainable project, not a hardware business.

Related: [architecture](ARCHITECTURE.md), [security](SECURITY.md),
[current setup](USAGE.md), [implementation roadmap](ROADMAP.md).
