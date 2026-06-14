# firmware

ESP32 firmware. PlatformIO + Arduino C++.

## One-time setup

1. Install PlatformIO via uv (system Python is too bleeding-edge for the pacman build):
   ```fish
   uv tool install --with pip platformio
   ```

2. Install PlatformIO udev rules so auto-reset / ModemManager-ignore works:
   ```fish
   curl -fsSL https://raw.githubusercontent.com/platformio/platformio-core/develop/platformio/assets/system/99-platformio-udev.rules \
     | sudo tee /etc/udev/rules.d/99-platformio-udev.rules
   sudo udevadm control --reload-rules && sudo udevadm trigger
   ```

3. Add yourself to `uucp` (serial port access):
   ```fish
   sudo gpasswd -a $USER uucp
   ```
   Re-login for the group change to take effect.

4. Copy the secrets header. Post-Slice-3 it holds only `RELAY_URL` — the
   relay base URL that seeds the `relay_url` NVS key on first boot. Per-unit
   identity (device_id, factory_secret) and Wi-Fi creds are no longer compiled
   in; they arrive via NVS (see below). The default `RELAY_URL` already points
   at production, so editing is usually unnecessary:
   ```fish
   cp include/secrets.h.example include/secrets.h
   nvim include/secrets.h   # only if you need a non-default relay URL
   ```

## Build / flash / monitor

NVS lives in its own flash partition and **survives reflashes** — identity
(`device_id`, `factory_secret`), Wi-Fi creds, and the issued `device_token`
all persist across a normal `pio run -t upload`. Only `pio run -t erase` wipes
it. Seeds (compile-time macros) never overwrite an existing NVS key, so
changing `RELAY_URL` or re-provisioning a unit requires `pio run -t erase`
first.

### Factory / first flash

A brand-new unit needs its per-unit identity. Run `relay provision-device`
(on the relay host) — it prints the exact command, which passes the secrets
via environment variables (`pio run` has no `-D` option; platformio.ini's
`${sysenv.*}` interpolation turns them into C-string macros):

```fish
env WAKEBOX_DEVICE_ID='WB-...' WAKEBOX_FACTORY_SECRET='...' pio run -e factory -t upload
```

As part of provisioning, pass `relay provision-device --qr <file.svg>` to emit
an SVG QR label of the unit's setup URL — print it and apply it to the physical
device. The same setup URL is also rendered as a scannable QR preview in the
terminal for quick verification. (The QR encodes only the setup URL, never the
factory_secret.)

For dev units you can skip the captive portal by pre-seeding Wi-Fi with two
optional env vars on the same command:

```fish
env WAKEBOX_DEVICE_ID='WB-...' WAKEBOX_FACTORY_SECRET='...' \
    WAKEBOX_WIFI_SSID='my-2ghz-ssid' WAKEBOX_WIFI_PASS='my-pass' \
    pio run -e factory -t upload
```

### Daily dev

Once a unit has been factory-flashed, reflashing firmware does **not** touch
its NVS identity, so the plain commands are all you need:

```fish
pio run                          # build
pio run -t upload                # build + flash via /dev/ttyUSB0
pio device monitor               # serial console at 115200
pio run -t upload -t monitor     # all in one
pio run -t erase                 # wipe NVS (forces re-seed + re-provision)
```

### Reset button

Hold **BOOT (GPIO0)** for 10s → wipes Wi-Fi creds + the issued device token
(identity `device_id` / `factory_secret` survive) → reboots into the setup AP
mode for re-onboarding.

## LSP setup (clangd)

Generate `compile_commands.json` so clangd can resolve Arduino headers:

```fish
pio run -t compiledb
```

`.clangd` in this directory strips xtensa-gcc-only flags and adds explicit
`-isystem` paths to the toolchain headers. Regenerate paths if the toolchain
version changes:

```fish
xtensa-esp32-elf-g++ -E -x c++ -v /dev/null
```

## Notes

- Long-polls the relay at `RELAY_URL` (in `secrets.h`) for wake commands.
- Onboard LED (GPIO 2) blinks per state machine; see `docs/DESIGN.md` for the
  pattern table.
