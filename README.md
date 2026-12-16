# WakeBox

Wake your home PC or server from anywhere using a $5 ESP32 and a private browser link. No account, no app, and no port forwarding.

- **Hosted pilot (invite-only):** <https://wakebox.tech> ([setup](https://wakebox.tech/setup), [docs](https://wakebox.tech/docs))
- **Self-hosted:** [run your own relay](docs/SELF-HOSTING.md)

## How it works

```text
Browser / phone ──HTTPS──▶ Relay ◀──outbound poll── ESP32 ──LAN UDP:9──▶ Home PCs
```

- **No port forwarding:** the ESP32 keeps an outbound HTTPS long-poll open to the relay.
- **One board covers your whole LAN:** add as many Ethernet machines as you want on the same network. A second board is only needed for a second location.
- **No accounts or passwords:** setup gives you a private `/d/...` dashboard URL you can bookmark or add to your phone's home screen.
- **Wi-Fi credentials stay local:** you enter your home Wi-Fi password only inside the board's temporary `192.168.4.1` portal, never on the relay website.

## Quick start

1. Enable Wake-on-LAN in your computer's BIOS/UEFI and OS, and note its wired MAC address ([Wake-on-LAN guide](docs/WAKE-ON-LAN.md)).
2. Open [wakebox.tech/setup](https://wakebox.tech/setup) (or your own relay's `/setup`) in a desktop browser with Web Serial and flash the firmware over USB.
3. Pair the board with your invite code over USB, then join its temporary `WakeBox-...` Wi-Fi to save your home 2.4 GHz network.
4. Save your private dashboard link, add your computer's MAC address, and wake it from anywhere.

See [docs/QUICKSTART.md](docs/QUICKSTART.md) for the full walkthrough.

## Supported hardware

- **Tested:** classic ESP32 development boards with an ESP32-D0WD-V3 chip, 4 MB flash, and a CP210x USB bridge (PlatformIO `esp32dev`).
- **Experimental:** ESP32-S3 (`esp32s3-cdc` for native USB-CDC and `esp32s3-uart` for USB-to-UART bridge boards, 4 MB DIO layout). Both build in CI and are available in the web installer, though hardware testing is still in progress.
- **Other chips:** ESP32-S2 and C3 boards need a separate build.

If you get WakeBox running on another board, open an issue with the board model, chip revision, USB bridge, and browser version.

## Self-hosting

The relay is a single Go binary with an embedded SQLite database, web UI, and firmware installer. Self-hosting requires a public domain with a Let's Encrypt certificate (the firmware trusts ISRG Root X1). See [docs/SELF-HOSTING.md](docs/SELF-HOSTING.md) for installation, systemd units, and backups.

## Documentation and layout

| Directory | Purpose |
|---|---|
| [`firmware/`](firmware/README.md) | PlatformIO / Arduino firmware (`esp32dev`, `esp32s3-cdc`, `esp32s3-uart`), captive portal, USB pairing, HTTPS polling, and WoL |
| [`relay/`](relay/README.md) | Go + SQLite + HTMX relay server, embedded web installer, private dashboards, and CLI tools |
| `deploy/` | Systemd units, Cloudflare firewall helper, privacy config, and backup scripts |

Further reading: [Quickstart](docs/QUICKSTART.md), [Wake-on-LAN setup](docs/WAKE-ON-LAN.md), [Self-hosting](docs/SELF-HOSTING.md), [Security model](docs/SECURITY.md), [Operator reference](docs/USAGE.md), [Roadmap](docs/ROADMAP.md).

## Support

WakeBox is free and open source. If it's useful to you, you can [support development and hosting via GitHub Sponsors](https://github.com/sponsors/klnstprx).

## License

WakeBox's own code is [MIT licensed](LICENSE). Bundled assets and dependencies retain their [own licenses](THIRD_PARTY_NOTICES.md); firmware distribution has [additional requirements](firmware/THIRD_PARTY_NOTICES.md).
