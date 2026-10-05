# Firmware distribution notices

This document records the third-party components observed in the WakeBox 0.4.3
`esp32dev` build. It describes the supplied release materials; it is not legal
certification.

## Direct dependencies

| Component | Version used | License | Source |
| --- | --- | --- | --- |
| Arduino-ESP32 | 2.0.17 | LGPL-2.1-or-later | <https://github.com/espressif/arduino-esp32/tree/2.0.17> |
| ArduinoJson | 6.21.6 | MIT | <https://github.com/bblanchon/ArduinoJson/tree/v6.21.6> |
| WakeOnLan | 1.1.7 | MIT | <https://github.com/a7md0/WakeOnLan/tree/1.1.7> |

The PlatformIO framework package used for the inspected build was
`framework-arduinoespressif32 3.20017.241212+sha.dcc1105b`. Its installed core
identifies itself as Arduino-ESP32 2.0.17. The application configuration pins
these direct library versions in [`platformio.ini`](platformio.ini).

### ArduinoJson

```text
Copyright © 2014-2026, Benoit BLANCHON

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the “Software”), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED “AS IS”, WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

### WakeOnLan

```text
Copyright (c) 2019 a7md0

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## What the inspected binary links

`firmware/.pio/build/esp32dev/firmware.map` shows the application linked with
Arduino-ESP32 libraries including `libFrameworkArduino.a`, `libWiFi.a`,
`libWiFiClientSecure.a`, `libHTTPClient.a`, `libWebServer.a`, `libDNSServer.a`,
`libFS.a`, and `libPreferences.a`; WakeOnLan; and precompiled ESP-IDF archives
from the framework package. The map is the source of truth for a release and
must be reviewed again after each toolchain update.

## Relinking materials

Arduino-ESP32 is declared LGPL-2.1-or-later. A public firmware release must,
at a minimum, give recipients prominent LGPL notice and a copy of the LGPL,
and provide the materials needed under LGPL-2.1 §6 to modify the LGPL-covered
library and relink the application. For a browser-downloadable binary, make
those materials available from the same release location as the binary.

The release workflow must therefore publish a versioned relinking kit that
contains:

1. the complete corresponding source for the exact Arduino-ESP32 framework
   package and any changes used to produce its libraries, together with its
   license notices;
2. the exact precompiled ESP-IDF and framework archive inputs selected by the
   release map, plus their applicable notices. ESP-IDF's Apache-2.0 source is
   useful provenance but is not an LGPL relinking prerequisite;
3. either the complete WakeBox application source plus reproducible build
   instructions, or the application object files and link command from the
   release build;
4. the exact PlatformIO platform/framework/toolchain versions, package hashes,
   partition table, linker inputs, and the generated `firmware.map`; and
5. the MIT notices for ArduinoJson and WakeOnLan.

Run the packager after a clean verbose release build. The generated archive
contains the application source and objects, Arduino framework source, exact
built framework/dependency archives, ESP-IDF SDK archives, linker scripts,
package metadata and hashes, the final linker invocation, and an executable
`relink.sh`. Publish the versioned archive beside the firmware binaries.

The SDK archive inventory is evidence of the distributed inputs rather than a
legal classification of every object inside each archive. ESP-IDF's primary
license is Apache-2.0, while upstream components and Espressif binary libraries
can carry additional terms. Exact source revisions are recorded in the kit so
recipients can audit those distinctions against the corresponding repositories.
