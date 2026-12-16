# Firmware

Credential-free Arduino firmware for the classic ESP32 `esp32dev` PlatformIO
target. Version 0.5.0 implements the protected captive portal, USB pairing
code handoff, versioned active and pending NVS records, self-service
enrollment/recovery, authenticated relay polling, and WoL broadcast.

## Build

PlatformIO and the ESP32 platform are pinned by configuration/CI:

```sh
pio run -e esp32dev
```

The post-build hook writes `dist/manifest.json`, `SHA256SUMS`, and versioned
bootloader, partition, boot-app, and application binaries. Flash offsets come
from PlatformIO's build environment rather than a separately maintained release
script.

For a local USB upload that preserves NVS:

```sh
pio run -e esp32dev -t upload
```

The browser and command-line release flow is documented in
[USAGE.md](../docs/USAGE.md). A full erase destroys Wi-Fi, ownership, and
recovery credentials.

## Setup behavior

A clean board starts a protected 30-minute setup AP. Send `WB_SETUP_INFO` over a
115200-baud serial connection to receive one JSON line with response version,
firmware version, setup state, and, while the AP is active, its SSID/password,
portal address, and enrollment/Wi-Fi state. Send `WB_SETUP_CODE WB1....` while
the AP is active to store a registration or recovery pairing code over USB so
the user does not need to paste it in the captive portal. AP credentials appear
only while setup is active and are not printed in normal logs or returned for
normal and waiting states.

Portal POSTs require the AP IP Host and a random form token. Setup codes must be
version 1, purpose `register` or `recover`, and carry an HTTPS origin. Firmware
uses only the embedded ISRG Root X1 trust anchor in this milestone.

The portal lists nearby 2.4 GHz Wi-Fi networks and accepts manual entry for
hidden networks. The list updates without reloading form fields; scans retry
after startup failures and are bounded by the session scan limit. Setup codes
start with `WB1.`; the invite code belongs only
on the relay's setup page. Resubmitting the same pending enrollment preserves
its proposed device credentials.

Hold BOOT for ten seconds and release to request setup without deleting active
credentials. Wi-Fi changes update only Wi-Fi keys. Recovery preserves the
recovery secret and sends a newly proposed polling token. A fresh board whose
setup window expires waits for physical setup request.

## Hardware status

The image compiles for `esp32dev`, but compilation is not a support claim for
every ESP32 development board. Record the exact board, USB bridge, browser, and
physical results in [USAGE.md](../docs/USAGE.md) before publishing compatibility.
