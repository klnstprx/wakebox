# ESP Web Tools vendoring

Version: 10.4.0

Source: `https://unpkg.com/esp-web-tools@10.4.0/dist/web/`

Only the installer entry point, shared UI chunks, and classic ESP32 and ESP32-S3
flasher chunks are included. SHA-256:

```text
46128e030adf46ce3876ac28ca2103ee842cc50526e49409e8430e3b4c795f79  esp-web-tools.js
6dcfc30fb4bbf18e19a141c5eb9a694edafc5d4480b45762c221173f47effdb5  install-dialog-im156JnI.js
1967f0ef76d492c982284c15c48f5c5022a37137786bc16a1e2d012cf69a2166  index-Dt9w-IG1.js
ec2dd4fca5b46a9655b153312d2d1183b2a7fbaec4073955839a4a0432df04d0  esp32-DNPRK0Ay.js
6a874d98e77dba5602100660c1c0cf1d3b3e6c0bc7b07ce3959d77c6106cef66  esp32s3-DQt_R3ZE.js
57581b04181316599594acb500b7a36316e9861f244508fb3c9efe0ccad9f27e  stub_flasher_32-BLbsWvxO.js
7c05cb1dc75da8ebca5199e53de474e037f82ce5bf1978330a35354e40e87494  stub_flasher_32s3-CiJyd6Fk.js
ad32b41ad8507aed4f7241178d9a472457355ecf0282faaa655de3ea37809c9a  styles-sT2V1cOw.js
```

See `ESP_WEB_TOOLS_LICENSE.txt` for the upstream ESP Web Tools license and
`ESP_WEB_TOOLS_DEPENDENCY_LICENSES.txt` for the complete license texts and
copyright notices for runtime dependencies included in these bundles.

The runtime versions come from the upstream 10.4.0 `package-lock.json`:
`@material/web` 2.4.1, `esptool-js` 0.6.0,
`improv-wifi-serial-sdk` 2.8.0, `lit` 3.3.3,
`@lit/reactive-element` 2.1.0, `lit-element` 4.2.0,
`lit-html` 3.3.0, `tslib` 2.8.1, and `pako` 2.2.0.
`stub_flasher_32-BLbsWvxO.js` and `stub_flasher_32s3-CiJyd6Fk.js` contain the ESP32 and
ESP32-S3 flasher stubs copied by `esptool-js` from esptool v4.7.0. The dependency
notice file records its GPL-2.0-or-later terms, copyright notice, and
corresponding source URL.

The esptool-js README still names v4.6.1, but commit `3a01130eaead804a0acc0f55351834279f777088`
updated its stub JSONs without updating that README. The vendored ESP32 stub's
code and data both match the official v4.7.0 JSON byte-for-byte.

The complete esptool v4.7.0 source archive, including `flasher_stub/` and its
build scripts, is also supplied here as `esptool-v4.7.0-source.tar.gz` and served
at `/static/esptool-v4.7.0-source.tar.gz`. The relay release includes the same
archive under `licenses/ESP32-flasher-stub-source.tar.gz`.

Source commit: `bff93341542e19ac83d2693ccd08598828c44a21`.
Archive source: <https://codeload.github.com/espressif/esptool/tar.gz/bff93341542e19ac83d2693ccd08598828c44a21>.
SHA-256: `685ac81562d9277f430b4344dfd3e9fe2bb8ca761d1820072c125d34c5480548`.
