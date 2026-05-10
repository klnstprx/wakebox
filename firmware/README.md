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

4. Copy and fill in secrets:
   ```fish
   cp include/secrets.h.example include/secrets.h
   nvim include/secrets.h
   ```

## Build / flash / monitor

```fish
pio run                          # build
pio run -t upload                # build + flash via /dev/ttyUSB0
pio device monitor               # serial console at 115200
pio run -t upload -t monitor     # all in one
```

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
