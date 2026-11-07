# Self-hosting a relay

Run your own WakeBox relay instead of the hosted one at wakebox.tech. The relay
is one Go binary with an embedded SQLite database, web pages and firmware
installer.

**Status (2026-11-07).** These steps were tested from the release archive in a
clean Debian 13 environment: checksum verification, installation, HTTPS with a
supplied certificate, invites, restarts, an upgrade across database migrations,
and backup/restore. Not yet tested: a real Let's Encrypt certificate together
with a board, the full systemd sandbox on a fresh server, and moving a board
from the hosted relay. Known limitation: a self-hosted relay's public pages still
show the hosted pilot's wording, and `/.well-known/security.txt` names
wakebox.tech as the security contact.

## What you need

- A Linux amd64 server reachable from the internet, with a domain name pointing
  at it.
- A certificate that chains to **ISRG Root X1** (Let's Encrypt). The firmware
  trusts nothing else, so self-signed certificates and most other CAs won't work
  with a board.
- Packages: `ca-certificates`, `curl`, `sqlite3` (backups), and an ACME client
  such as `certbot`.

## 1. Download and verify

Download `wakebox-<version>-linux-amd64.tar.gz` and `SHA256SUMS` from the
project's GitHub release, then:

```sh
sha256sum -c SHA256SUMS
tar xzf wakebox-<version>-linux-amd64.tar.gz
cd wakebox-<version>-linux-amd64 && sha256sum -c SHA256SUMS
```

The archive contains the `relay` binary, licenses and notices.

## 2. Install

```sh
sudo useradd --system --home-dir /var/lib/wakebox --shell /usr/sbin/nologin wakebox
sudo install -d -o wakebox -g wakebox -m 0750 /var/lib/wakebox
sudo install -m 0755 relay /usr/local/bin/relay
sudo install -m 0644 deploy/wakebox-relay.service /etc/systemd/system/
sudo install -d /etc/systemd/system/wakebox-relay.service.d
sudo install -m 0644 deploy/relay-resource-limits.conf \
  /etc/systemd/system/wakebox-relay.service.d/resource-limits.conf
```

The `deploy/` files are in the source repository. Then edit
`/etc/systemd/system/wakebox-relay.service`:

- Set `WAKEBOX_BASE_URL` to `https://your.domain`.
- **Remove `WAKEBOX_TRUST_CF_IP=1`** unless you use Cloudflare or a proxy as
  described below. With it, anyone who can reach the relay directly can fake
  their IP address and avoid rate limits.

## 3. HTTPS

Choose one layout.

**A. The relay terminates TLS on :443** (simplest). The unit expects the
certificate chain at `/etc/ssl/wakebox/origin.crt` and the key at
`/etc/ssl/wakebox/origin.key`. Use the *full chain* (`fullchain.pem`), not
`cert.pem` alone, and make the key readable by the relay user:

```sh
sudo certbot certonly --standalone -d your.domain   # the relay doesn't use port 80
sudo install -d -m 0750 -o root -g wakebox /etc/ssl/wakebox
```

The relay reads the certificate only at startup, so copy it and restart on every
renewal with a deploy hook, `/etc/letsencrypt/renewal-hooks/deploy/wakebox.sh`
(mode 0755):

```sh
#!/bin/sh
install -m 0644 -o root -g wakebox "$RENEWED_LINEAGE/fullchain.pem" /etc/ssl/wakebox/origin.crt
install -m 0640 -o root -g wakebox "$RENEWED_LINEAGE/privkey.pem"   /etc/ssl/wakebox/origin.key
systemctl restart wakebox-relay
```

Run it once by hand (`sudo RENEWED_LINEAGE=/etc/letsencrypt/live/your.domain
/etc/letsencrypt/renewal-hooks/deploy/wakebox.sh`) to install the first copy.

**B. Behind a reverse proxy** (nginx, Caddy) that terminates TLS. Install
`deploy/relay-behind-proxy.conf` as
`/etc/systemd/system/wakebox-relay.service.d/proxy.conf`; the relay then listens
on `127.0.0.1:8081` without TLS. Proxy everything to it with buffering off and a
read timeout above 30 seconds (boards hold requests open for 25 seconds).

Behind a proxy every request comes from `127.0.0.1`, so per-IP limits would
apply to all users together. Pass the real client address in
`CF-Connecting-IP` and keep `WAKEBOX_TRUST_CF_IP=1`:

```nginx
proxy_set_header CF-Connecting-IP $remote_addr;   # without Cloudflare
# behind Cloudflare instead: proxy_set_header CF-Connecting-IP $http_cf_connecting_ip;
#   and allow only Cloudflare's address ranges to reach the proxy
```

## 4. Start and open registration

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now wakebox-relay
curl -s https://your.domain/healthz        # {"status":"ok"}
```

New registrations are off by default. Turn them on with a drop-in containing
`Environment=WAKEBOX_ENROLLMENT_ENABLED=1`, restart, and create an invite for
each board:

```sh
sudo -u wakebox env WAKEBOX_DB=/var/lib/wakebox/wakebox.db relay create-invite -ttl 168h
sudo -u wakebox env WAKEBOX_DB=/var/lib/wakebox/wakebox.db relay revoke-invite < invite.txt
```

`revoke-invite` reads the invite from standard input and prints nothing on
success. Then follow the [Quickstart](QUICKSTART.md) using your relay's
`/setup` page; it serves the matching firmware.

Other settings (limits, privacy notice, contribution link, contact form) are
listed in [USAGE.md](USAGE.md#relay-deployment). Publish your own operator
section of `/privacy` with `WAKEBOX_OPERATOR_NOTICE`; you are responsible for
your users' data.

## 5. Backups

```sh
sudo install -m 0755 deploy/backup.sh /usr/local/sbin/wakebox-backup
sudo install -m 0644 deploy/wakebox-backup.service deploy/wakebox-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now wakebox-backup.timer    # enable the timer, not the service
```

This keeps seven days of verified, compressed copies in `/var/backups/wakebox`.
Copy them off the server too. `deploy/nas-backup-pull.sh` (with
`deploy/backup-serve.sh` and `deploy/backup-export.sh`) is the tested way: another
machine pulls the archives over SSH with a read-only key. `backup.sh` can also
upload with rclone via `WAKEBOX_BACKUP_REMOTE`, but that path is untested and the
unit's `ProtectHome=true` hides rclone's default config in `/root`.

To restore:

```sh
sudo systemctl stop wakebox-relay
sudo rm -f /var/lib/wakebox/wakebox.db-wal /var/lib/wakebox/wakebox.db-shm
zcat /var/backups/wakebox/wakebox-<time>.db.bak.gz | sudo tee /var/lib/wakebox/wakebox.db >/dev/null
sudo chown wakebox:wakebox /var/lib/wakebox/wakebox.db
sudo sqlite3 /var/lib/wakebox/wakebox.db 'PRAGMA integrity_check'   # must print "ok"
sudo systemctl start wakebox-relay
```

## 6. Updates

Back up first, then replace the binary and restart:

```sh
sudo systemctl start wakebox-backup.service
sudo install -m 0755 relay /usr/local/bin/relay
sudo systemctl restart wakebox-relay
```

Database migrations run automatically at startup. Keep the previous binary; in
testing it still started on a migrated database, so rolling back is possible.
`deploy/deploy.sh` is the hosted operator's script and is tied to wakebox.tech.

## Moving a board from the hosted relay

Not yet tested. The expected path: register the board again from your relay's
`/setup` page (with an invite from your relay), save the new dashboard link, add
your computers again, then ask the hosted relay's operator to delete the old
record through its contact form.
