# Relay

Go relay, SQLite control plane, browser installer, and private-link dashboard.

## Development

```sh
make test
make build
```

`/setup` serves the locally hosted ESP Web Tools 10.4.0 installer and Web Serial
setup UI. The enrollment API uses hashed owner/setup credentials, 30-minute
pending records, 24-hour idempotency receipts, transactional capacity checks,
and credential-versioned device authentication.

New registration is disabled by default. Set
`WAKEBOX_ENROLLMENT_ENABLED=1` after taking a database backup. Configuration,
migration, recovery, and command-line flashing are in
[USAGE.md](../docs/USAGE.md); protocol details are in
[ARCHITECTURE.md](../docs/ARCHITECTURE.md).

The supported administrative CLI commands are `serve`, `create-device`,
`create-bookmark`, `delete-device`, `delete-bookmark`, `create-invite`, and
`revoke-invite`. Device creation remains for development; bookmark and invite
commands are operator administration. Factory provisioning is no longer a
supported command.

ESP Web Tools files are vendored from version 10.4.0 and accompanied by its
license. The production workflow builds firmware first, then embeds that exact
artifact into the relay binary.

A source checkout contains the manifest, with firmware binaries supplied by the
build. To use the local browser installer, build/package firmware and copy its
release files into `internal/ui/static/firmware/` before compiling the relay.
See [release instructions](../docs/RELEASE.md) for the complete package.
