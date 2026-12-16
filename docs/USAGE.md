# Setup, recovery, and deployment

Updated: 2026-12-16. New users should start with [QUICKSTART.md](QUICKSTART.md);
this page is the operator and recovery reference.

## Browser setup

You need a USB data cable, a desktop browser with Web Serial, a classic ESP32
board matching the `esp32dev` build, 2.4 GHz Wi-Fi, and a target on the same LAN
broadcast domain with WoL enabled. The exact supported retail board is pending
the physical verification record below.

1. Obtain an invite from the relay operator before flashing. For the hosted
   pilot, request one at `https://wakebox.tech/#request-access`. Open the relay's
   `/setup` page on the **New board** tab and connect the ESP32 by USB.
2. Select **Connect and install**. On a first installation, choose erase. When
   installation finishes, click **Done**. For a firmware update, use the
   **Update firmware** tab and leave erase unchecked unless you intentionally
   want a new device and will recreate its targets.
3. In step 2, enter your invite code and select **Pair this board**. Setup reads
   the board's temporary Wi-Fi network and password over USB and sends the relay
   pairing code directly to the board. (If talking to older `0.4.x` firmware, it
   shows a `WB1.` pairing code to copy manually.)
4. Join the board's temporary `WakeBox-...` Wi-Fi shown in step 3, open
   `http://192.168.4.1/`, choose your home 2.4 GHz Wi-Fi, enter its password,
   and save.
5. Reconnect the computer to its normal network and return to the original tab.
   The tab keeps pending state in `sessionStorage` and shows the private
   dashboard link when redemption completes.
6. Save that link, add a target label and MAC, and test from outside the home
   network.

Do not close the original setup tab before saving the dashboard link. The owner
secret never enters the board's setup code and the relay cannot recover its raw
value.

## Recovery and Wi-Fi changes

Hold BOOT for ten seconds, then release it. The board starts a new protected
30-minute setup session without clearing saved Wi-Fi or relay credentials.
Open `/setup` and switch to **Recover / Wi-Fi**.

- **Change Wi-Fi** replaces only the network name and password. Select
  **Show board Wi-Fi details**, join the temporary network, open
  `http://192.168.4.1/`, and save the new Wi-Fi. Dashboard links, targets,
  polling token, and recovery secret remain valid.
- **Recover access** confirms that every old dashboard link will stop working,
  creates a recovery code, and sends it to the board over USB. When the board
  already has saved Wi-Fi credentials, it restarts onto that network and
  completes recovery automatically without switching Wi-Fi. Recovery preserves
  targets and Wi-Fi, rotates the polling token, and creates one replacement
  owner link.

A full flash erase deletes the board's recovery secret. Register it as a new
device afterward and recreate targets; old target rows stay associated with the
old relay record until an operator deletes it.

## Command-line flashing fallback

Download the four files and `SHA256SUMS` from the same CI firmware artifact used
by the browser installer, verify checksums, then run:

```sh
esptool.py --chip esp32 --baud 460800 write_flash \
  0x1000 wakebox-0.5.1-bootloader.bin \
  0x8000 wakebox-0.5.1-partitions.bin \
  0xe000 wakebox-0.5.1-boot-app0.bin \
  0x10000 wakebox-0.5.1-firmware.bin
```

For ESP32-S3 (`esp32s3-cdc` or `esp32s3-uart`, experimental 4 MB DIO layout),
use `--chip esp32s3` and flash the bootloader at `0x0`.
Add `erase_flash` before `write_flash` only for a deliberate full erase.

## Relay deployment

Registration requires both enabled enrollment and an unused invite. Create an
invite on the relay host with the same database used by the service:

```sh
sudo -u wakebox env WAKEBOX_DB=/var/lib/wakebox/wakebox.db \
  /usr/local/bin/relay create-invite -ttl 168h
```

The command prints the invite once; send it privately. An accepted registration
reserves it, and successful redemption consumes it. Recovery and USB updates
do not require another invite. To revoke an invite, run `relay revoke-invite`
against the same database and supply the invite on standard input.

The optional access-request form uses the settings in
[`deploy/contact.env.example`](../deploy/contact.env.example). Keep the populated
file at `/etc/wakebox/contact.env`, owned by root with mode `600`, and load it
using [`deploy/relay-contact.conf`](../deploy/relay-contact.conf). Never commit
SMTP credentials. The form sends only to the configured maintainer address;
the visitor's address becomes Reply-To.

Back up SQLite before deploying the migration:

```sh
sqlite3 /var/lib/wakebox/wakebox.db ".backup '/var/lib/wakebox/wakebox-pre-enrollment.db'"
```

Build and start the relay with an absolute database path and external HTTPS
origin. New registrations are off by default:

```sh
WAKEBOX_DB=/var/lib/wakebox/wakebox.db \
WAKEBOX_BASE_URL=https://relay.example \
WAKEBOX_ENROLLMENT_ENABLED=1 \
./relay serve -addr :8080
```

| Environment variable | Default |
|---|---:|
| `WAKEBOX_MAX_DIY_DEVICES` | 100 |
| `WAKEBOX_MAX_PENDING_ENROLLMENTS` | 100 |
| `WAKEBOX_MAX_ENROLLMENT_RECEIPTS` | 1000 |
| `WAKEBOX_ENROLLMENTS_PER_IP_HOUR` | 5 |
| `WAKEBOX_MAX_TARGETS` | 32 |
| `WAKEBOX_MAX_BOOKMARKS` | 8 |
| `WAKEBOX_OPERATOR_NOTICE` | unset: `/privacy` says the operator hasn't published details |
| `WAKEBOX_CONTRIBUTE_URL` | unset: no contribution link |

`WAKEBOX_OPERATOR_NOTICE` names an HTML file with the operator's section of the
privacy notice (who runs the relay, providers, log and backup retention); see
[`deploy/privacy-operator.html`](../deploy/privacy-operator.html) for the hosted
relay's version. The relay reads it at startup and refuses to start if it is
missing or unreadable: the `wakebox` user needs to reach it, so give the
group search access to its directory (`/etc/wakebox` is `0710 root:wakebox`)
and the file `0640 root:wakebox`. `WAKEBOX_CONTRIBUTE_URL` must be an `https` URL.

### Capacity

Measured on 2026-11-07 with simulated boards against a local relay: 250 boards
long-polling used about 40 MB RSS, 17 threads and under 1% of one CPU core, far
inside the systemd limits in `deploy/relay-resource-limits.conf`. Long-polls
have their own concurrency pool (2048), separate from the 256 shared by
dashboards, wakes and enrollment, so online boards can't starve other requests.
The defaults above are the recommended pilot values; enable registration only
while invites are outstanding.

Beyond roughly 300 boards, check two things outside the relay first. Each
long-poll holds two nginx connections, and Debian's default
`worker_connections 768` per worker caps how many fit. The relay also logs every
request, which reaches the unit's `LogRateLimitBurst=300` per 30 s at about 300
boards; past that, journald drops request lines (service is unaffected).

IPv6 clients are rate-limited per /64 network. When the limiter's table of
recent clients is full, the least recently used entries are evicted rather than
new clients being refused.

Set `WAKEBOX_TRUST_CF_IP=1` only when a protected Cloudflare origin supplies
`CF-Connecting-IP`. Disabling enrollment later blocks new `register`
enrollments; recovery, polling, wake, and redemption retries for already
accepted enrollments continue.

SQLite migrations preserve legacy rows. They are not automatically deleted or
transferred. Legacy bearer tokens and claim/pair routes no longer work. Reflash
every existing factory unit with the generic image, register it again, and
recreate its targets.

The same relay serves installer scripts and firmware files. The production CI
build downloads the firmware job's versioned artifact before compiling the Go
binary, so the embedded manifest paths resolve without another asset host.

## Hardware/browser verification record

Automated status on 2026-12-16: relay tests, `go test -race ./...`,
`go vet ./...`, and `govulncheck` pass on Go 1.26.12; `esp32dev` firmware 0.5.0
compiles, passes checksum verification, and passes ELF relinking in CI with
PlatformIO 6.1.18 and Espressif platform 6.10.0.

Physical status on 2026-12-16: the user's boards identify as ESP32-D0WD-V3,
revision 3, 4 MB flash, with a CP210x USB bridge (10c4:ea60, CP2102). Retail
board model is unknown. All physical checks for 0.5.0 passed against the live
relay at `wakebox.tech` using Firefox 161.0.1 (aarch64), while the first
ESP32-D0WD-V3 board (`WB-9e807418e53a3630`) stayed online waking a Linux
desktop.

| Check | Board / browser | Result |
|---|---|---|
| Browser installation, protected AP and enrollment | ESP32-D0WD-V3 / CP2102 (`10c4:ea60`), Firefox 161.0.1 (aarch64), firmware 0.5.0 | 2026-12-16: browser flash, USB pairing handoff, and protected portal setup completed |
| USB setup details survive reset/reconnect | ESP32-D0WD-V3 / CP210x, direct serial | passed three times on 0.4.1; confirmed again in browser on 0.5.0 |
| Captive portal Wi-Fi scan after restart | Second ESP32-D0WD-V3 board, firmware 0.4.3 | 2026-10-03: six networks detected on each of two restarts; browser picker test preserves typed fields and selection |
| Interrupted enrollment and power loss | Second ESP32-D0WD-V3 / CP2102 (`10c4:ea60`), Firefox 161.0.1 (aarch64), firmware 0.5.0 | 2026-12-16: unplugged right after portal submit, replugged, and reloaded setup tab; completed once without a second invite (`WB-62c803fd36b46939`) and delivered a 102-byte WoL packet on UDP port 9 |
| Normal USB update preserves settings | Second ESP32-D0WD-V3 / CP2102 (`10c4:ea60`), Firefox 161.0.1 (aarch64), firmware 0.5.0 | 2026-12-16: first flash hit `Invalid head of packet (0x0)`; unplug/replug and non-erase retry succeeded with Wi-Fi, targets, and dashboard link preserved, followed by a 200 wake |
| Two clean boards use identical image | Two ESP32-D0WD-V3 boards (`WB-9e807418e53a3630` and `WB-62c803fd36b46939`) | 2026-12-16: both boards stayed online independently with isolated dashboards and target lists |
| Wake packet capture and target wake | Linux PC, same LAN; user-reported + macOS UDP :9 capture | 2026-10-05: magic packet captured and PC woke; 2026-12-16: 102-byte magic packet captured on UDP port 9 |
| Off-LAN wake | Linux PC; user-reported | 2026-10-05: wake confirmed from a different network |
| Wi-Fi change preserves dashboard | Second ESP32-D0WD-V3 / CP2102 (`10c4:ea60`), Firefox 161.0.1 (aarch64), firmware 0.5.0 | 2026-12-16: held BOOT 10s, changed Wi-Fi under Recover / Wi-Fi, kept original dashboard link and target, confirmed 200 wake |
| Lost-link recovery preserves targets and revokes old access | Second ESP32-D0WD-V3 / CP2102 (`10c4:ea60`), Firefox 161.0.1 (aarch64), firmware 0.5.0 | 2026-12-16: held BOOT 10s, USB auto-recovery finished in 9s onto saved Wi-Fi, old link returned 404, replacement link kept target and delivered 200 wake |

## Troubleshooting

| Symptom | Action |
|---|---|
| Browser cannot open serial | Use a secure context, close serial monitors and the installer dialog, then retry |
| `Invalid head of packet (0x0)` during flash | Unplug and replug the USB cable to flush the serial chip, then retry; non-erase updates keep saved Wi-Fi and settings |
| Setup-details timeout | Reset the board, confirm it is in the setup window, and retry the port |
| Portal rejects setup code | Create a fresh code on the same HTTPS relay and choose the matching register/recover action |
| Setup window expired | Hold BOOT for ten seconds and release |
| Dashboard returns 404 after recovery | Use the replacement link; old links were intentionally revoked |
| ESP32 is online but PC stays asleep | Check target MAC, BIOS/OS WoL, sleep state, board power, and guest/VLAN isolation |
