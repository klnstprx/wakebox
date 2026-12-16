# Public release

Updated: 2026-12-16. Candidate: 0.5.0. The repository is still private.
Source publication and opening hosted enrollment are separate decisions. Keep
hosted registration invite-only while finishing the physical verification and
operational work below.

## Verification record

| Area | Evidence | Remaining work |
| --- | --- | --- |
| Relay | Full and race-enabled tests, `go vet`, enrollment isolation, credential rejection, retry/recovery and capacity acceptance tests pass | Confirm the final pushed commit in CI |
| Dependency audit | Pinned Go 1.26.8 vulnerability check reports no reachable vulnerabilities | Repeat in CI; a Windows-only `x/sys` module advisory does not affect the Linux relay |
| Hardware | Browser enrollment, USB setup details, Wi-Fi scanning, captured magic packet, local and off-LAN PC wake confirmed | Physical recovery, Wi-Fi change, interrupted enrollment/power loss, settings-preserving USB update, and two-board isolation |
| Repository | Current source scan found no credentials; isolated Git rewrite preserved trees/topology and removed personal email metadata | Commit final changes, repeat scan/rewrite, then push rewritten history |
| Distribution | Project MIT license, bundled web asset notices, relay dependency license archive and firmware relinking package | Verify the exact CI artifacts before publishing a release |
| Hosted operations | Invite gating, TLS trusted by the firmware, resource limits, daily backups with off-host NAS copies, and restore drills from local and off-host copies pass | Explicit log retention and a complete privacy notice before external onboarding |

The full hardware record is in [USAGE.md](USAGE.md). These are observations,
not a claim that every board or PC is supported.

## Remaining board checks

Use the browser and portal for these checks; no serial terminal is needed.
Keep the existing private dashboard link available locally for comparison.

- Hold BOOT for ten seconds and release, then open **Recover / Wi-Fi** on `/setup`
  and click **Show board Wi-Fi details**. Join the temporary network and change
  the Wi-Fi configuration in the portal. Confirm the original dashboard link and
  target list still work after reconnection, then test a wake.
- Enter setup again, open **Recover / Wi-Fi** at `/setup`, confirm revocation,
  and click **Recover access**. Confirm the board finishes recovery over USB (or
  via the portal if Wi-Fi is unset) and save the replacement dashboard link.
  Verify targets remain and every previous link returns 404. Test another wake.
- On the **Update firmware** tab, install an update without selecting erase.
  Verify enrollment, Wi-Fi, targets and the current owner link survive.
- On a clean board, interrupt enrollment with power loss, then reconnect and
  reload the original setup tab. Verify completion without another device or
  invite reservation. Use a second clean board with the same image and confirm
  each dashboard shows only its own targets.

Record board/USB identifiers, browser version and outcomes in the verification
table. Save private links yourself; do not include credentials in the test log.

## Build the firmware distribution

Use PlatformIO 6.1.18. From the repository root:

```sh
pio run --project-dir firmware --environment esp32dev --target clean
export PLATFORMIO_BUILD_FLAGS="-fdebug-prefix-map=$PWD=/wakebox -fdebug-prefix-map=$HOME/.platformio=/platformio -ffile-prefix-map=$PWD=/wakebox -ffile-prefix-map=$HOME/.platformio=/platformio"
pio run --project-dir firmware --environment esp32dev --verbose > /tmp/wakebox-firmware-build.log 2>&1
python3 firmware/scripts/package_relinking_kit.py \
  --verbose-log /tmp/wakebox-firmware-build.log \
  --output firmware/dist/wakebox-0.5.0-relinking-kit.tar.gz
```

Publish the current `manifest.json`, its four versioned firmware parts,
`wakebox-0.5.0-relinking-kit.tar.gz` and `SHA256SUMS` together. The kit supplies
application objects/source, framework sources, exact archives/linker inputs,
license notices and `relink.sh`; the Arduino framework retains its LGPL license.
Build offsets come from PlatformIO rather than a separate release table. CI
verifies both checksum inventories and requires `relink.sh` to reproduce the
packaged ELF byte-for-byte, with the pinned toolchain on `PATH`.
Do not commit generated binaries or the relinking kit.

For a local production build, copy those six payload files and `SHA256SUMS`
into `relay/internal/ui/static/firmware/` before compiling the relay. CI downloads
that exact firmware artifact and embeds it automatically. The installer links
to the kit and checksums on the same relay origin.

## Build the relay distribution

From `relay/`, with the firmware assets in place:

```sh
export GOTOOLCHAIN=go1.26.8 GOOS=linux GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags='-s -w' -o relay-linux-amd64 ./cmd/relay
go run github.com/google/go-licenses/v2@v2.0.1 save ./cmd/relay \
  --ignore wakebox/relay --save_path dist/licenses
go run github.com/google/go-licenses/v2@v2.0.1 report ./cmd/relay \
  --ignore wakebox/relay > dist/licenses.csv
python3 scripts/package_release.py --version 0.5.0 \
  --binary relay-linux-amd64 --licenses dist/licenses \
  --license-report dist/licenses.csv --go-license "$(go env GOROOT)/LICENSE" \
  --output-dir dist
```

The archive contains the executable, WakeBox's MIT license, asset/firmware
notices, dependency license texts and an internal checksum inventory. An
adjacent `SHA256SUMS` verifies the archive itself. Generated archives omit local
owner names and normalize timestamps. Checksums detect corruption; they do not
authenticate a compromised download source.

The vendored installer includes a separate GPL-2.0-or-later ESP32 flasher stub.
Its complete esptool v4.7.0 source archive accompanies the browser bundle at
`/static/esptool-v4.7.0-source.tar.gz` and is included in the relay archive under
`licenses/ESP32-flasher-stub-source.tar.gz`. This is third-party software;
WakeBox's own source keeps its MIT license.

## Publish source and release assets

1. Review the final source diff and commit it using the configured GitHub
   noreply author address. Keep SMTP files, SQLite databases and original-history
   backup bundles outside the publishable tree.
2. Back up Git history privately and rewrite the personal author/committer
   address in an isolated mirror. Verify all tree hashes, commit topology and
   branch tips; scan the resulting history and final source for secrets.
3. Push only the intended branch from that mirror with an exact
   `--force-with-lease` against the observed remote tip. Do not use `--mirror`
   against GitHub. Confirm the remote branch contains no personal email
   metadata before changing repository visibility.
4. Wait for the pushed commit's test, firmware and relay build jobs. Download
   both artifacts, verify their checksums, and confirm the firmware kit relinks
   the packaged ELF. Only then draft the versioned release and attach the
   complete firmware distribution and relay archive with checksums.
5. Publish as a development prerelease until the physical matrix is complete.
   State the tested chip/USB interface and limitations; the retail board model
   and exact browser version are still unknown.

A history rewrite removes the address from reachable commit metadata. Existing
copies or GitHub's retained unreachable objects can still contain old commits;
rewriting is not a guarantee that historical copies disappear.

## Deploy the verified build

CI artifacts expire after 90 days (they had already expired once at 30 days,
leaving `deploy.sh` nothing to download). Attach every deployed build to a
GitHub release so a verified copy outlives the artifact.

`deploy/deploy.sh <run-id>` downloads the green CI archive, verifies its checksum,
extracts the executable, asks before deployment, runs the configured database
backup service, installs the executable and checks health through Cloudflare.
This requires the backup unit to be installed. Keep the previous executable and
database backup for rollback. Follow [USAGE.md](USAGE.md) for configuration.

Before inviting external users, complete the remaining physical checks, set log
retention, and publish the actual privacy and deletion behavior (including the
30-day off-host backup retention). Payments and product accounts remain separate work.
