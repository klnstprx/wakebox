# Third-party notices

WakeBox includes the following third-party files in its source tree and in the
web assets served by the relay. Their licenses apply to those files only; they
do not set the license for WakeBox itself.

## Compiled relay dependencies

The Linux relay release archive includes a generated license inventory and
complete license texts for its Go dependencies under `licenses/dependencies/`,
plus the Go runtime license. CI generates the inventory from the packages
compiled for Linux amd64 with `go-licenses` 2.0.1. WakeBox's own source remains
covered by the root MIT license.

## ESP Web Tools 10.4.0

The ESP Web Tools installer bundles in
`relay/internal/ui/static/esp-web-tools.js` and its adjacent chunks are from
[ESP Web Tools 10.4.0](https://github.com/esphome/esp-web-tools/releases/tag/10.4.0).
ESP Web Tools itself is licensed under the Apache License, Version 2.0. Its
bundled runtime dependencies additionally include Apache-2.0, BSD-3-Clause,
0BSD, MIT, and GPL-2.0-or-later code. The GPL-covered code is the ESP32
flasher stub matched to esptool v4.7.0; its corresponding
source is supplied in
[`relay/internal/ui/static/esptool-v4.7.0-source.tar.gz`](relay/internal/ui/static/esptool-v4.7.0-source.tar.gz),
served on the relay origin and included in its release archive. Complete license texts,
copyright notices, authoritative pinned sources, and vendored-file checksums
are in
[`relay/internal/ui/static/ESP_WEB_TOOLS_LICENSE.txt`](relay/internal/ui/static/ESP_WEB_TOOLS_LICENSE.txt),
[`relay/internal/ui/static/ESP_WEB_TOOLS_DEPENDENCY_LICENSES.txt`](relay/internal/ui/static/ESP_WEB_TOOLS_DEPENDENCY_LICENSES.txt),
and [`relay/internal/ui/static/ESP_WEB_TOOLS.md`](relay/internal/ui/static/ESP_WEB_TOOLS.md).

## htmx 1.9.12

`relay/internal/ui/static/htmx.min.js` is from
[htmx 1.9.12](https://github.com/bigskysoftware/htmx/tree/v1.9.12) and is
licensed under the Zero-Clause BSD license:

```text
Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH
REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY
AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT,
INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM
LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR
OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR
PERFORMANCE OF THIS SOFTWARE.
```

## Mona Sans

`relay/internal/ui/static/fonts/mona-sans-wght.woff2` and its identical copy
under `site/static/fonts/` are unmodified webfonts from
[Mona Sans](https://github.com/github/mona-sans), copyright © 2023 GitHub, with
Reserved Font Name "Mona Sans". They are licensed under the SIL Open Font
License, Version 1.1, reproduced below.

## IBM Plex Mono

`relay/internal/ui/static/fonts/ibm-plex-mono-400.woff2`,
`ibm-plex-mono-500.woff2`, and `ibm-plex-mono-600.woff2`, plus their identical
copies under `site/static/fonts/`, are unmodified webfonts from
[IBM Plex](https://github.com/IBM/plex), copyright © 2017 IBM Corp., with
Reserved Font Name "Plex". They are licensed under the SIL Open Font License,
Version 1.1, reproduced below.

## SIL Open Font License 1.1

```text
SIL OPEN FONT LICENSE Version 1.1 - 26 February 2007
-----------------------------------------------------------

PREAMBLE
The goals of the Open Font License (OFL) are to stimulate worldwide
development of collaborative font projects, to support the font creation
efforts of academic and linguistic communities, and to provide a free and
open framework in which fonts may be shared and improved in partnership
with others.

The OFL allows the licensed fonts to be used, studied, modified and
redistributed freely as long as they are not sold by themselves. The fonts,
including any derivative works, can be bundled, embedded, redistributed
and/or sold with any software provided that any reserved names are not used
by derivative works. The fonts and derivatives, however, cannot be released
under any other type of license. The requirement for fonts to remain under
this license does not apply to any document created using the fonts or their
derivatives.

DEFINITIONS
"Font Software" refers to the set of files released by the Copyright
Holder(s) under this license and clearly marked as such. This may include
source files, build scripts and documentation.

"Reserved Font Name" refers to any names specified as such after the
copyright statement(s).

"Original Version" refers to the collection of Font Software components as
distributed by the Copyright Holder(s).

"Modified Version" refers to any derivative made by adding to, deleting, or
substituting -- in part or in whole -- any of the components of the Original
Version, by changing formats or by porting the Font Software to a new
environment.

"Author" refers to any designer, engineer, programmer, technical writer or
other person who contributed to the Font Software.

PERMISSION & CONDITIONS
Permission is hereby granted, free of charge, to any person obtaining a copy
of the Font Software, to use, study, copy, merge, embed, modify, redistribute,
and sell modified and unmodified copies of the Font Software, subject to the
following conditions:

1) Neither the Font Software nor any of its individual components, in
Original or Modified Versions, may be sold by itself.

2) Original or Modified Versions of the Font Software may be bundled,
redistributed and/or sold with any software, provided that each copy contains
the above copyright notice and this license. These can be included either as
stand-alone text files, human-readable headers or in the appropriate
machine-readable metadata fields within text or binary files as long as those
fields can be easily viewed by the user.

3) No Modified Version of the Font Software may use the Reserved Font Name(s)
unless explicit written permission is granted by the corresponding Copyright
Holder. This restriction only applies to the primary font name as presented to
the users.

4) The name(s) of the Copyright Holder(s) or the Author(s) of the Font
Software shall not be used to promote, endorse or advertise any Modified
Version, except to acknowledge the contribution(s) of the Copyright Holder(s)
and the Author(s) or with their explicit written permission.

5) The Font Software, modified or unmodified, in part or in whole, must be
distributed entirely under this license, and must not be distributed under any
other license. The requirement for fonts to remain under this license does not
apply to any document created using the Font Software.

TERMINATION
This license becomes null and void if any of the above conditions are not met.

DISCLAIMER
THE FONT SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
OR IMPLIED, INCLUDING BUT NOT LIMITED TO ANY WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT OF COPYRIGHT, PATENT,
TRADEMARK, OR OTHER RIGHT. IN NO EVENT SHALL THE COPYRIGHT HOLDER BE LIABLE
FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, INCLUDING ANY GENERAL, SPECIAL,
INDIRECT, INCIDENTAL, OR CONSEQUENTIAL DAMAGES, WHETHER IN AN ACTION OF
CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF THE USE OR INABILITY TO USE
THE FONT SOFTWARE OR FROM OTHER DEALINGS IN THE FONT SOFTWARE.
```
