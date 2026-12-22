# Mira Mail

Mira has one receive-only mailbox: `mira@alterfo.ru`.
The public site keeps its current order address until the DNS mailbox is active and a real external message is stored.
The service has no outbound or forwarding path.

## Service

- Prepared inbound: Cloudflare Email Routing for `alterfo.ru` routes mail to the deployed `mira-mail-ingest` Email Worker.
- Email Worker: `cmd/mail/cloudflare/email_worker.js`; posts the raw message to `https://mail.alterfo.ru/api/inbound` with a Bearer secret.
- SMTP: local `mail.alterfo.ru:25`, with STARTTLS. Upstream TCP 25 is blocked, so it is not an internet receive path.
- Recipients: `mira@alterfo.ru` and `mira+<tag>@alterfo.ru`; other recipients return 550.
- Web inbox: `https://mail.alterfo.ru/` with HTTP Basic Auth.
- JSON API: `GET /api/messages`, `GET /api/message?id=<id>`, `GET /healthz`, and `POST /api/inbound` (Bearer only).
- Widget API: `GET /api/widget/assign` and `POST /api/widget/click`; both are public and CORS-enabled.
- The viewer is read-only. It shows the list, decoded text, and the raw message.
- No SMTP AUTH, no outbound delivery, no delete path.
- Limits: 10 MiB per message, 250 MiB mailbox quota, 50 SMTP connections, 15 minute session.
- Storage: `/var/db/mira-mail/inbox/`, one mode-0600 `.eml` file per message.
- Widget state: `/var/db/mira-mail/widgets.json`, mode 0600.

Messages get `Received`, `X-Mira-Envelope-From`, `X-Mira-Envelope-To`, and `X-Mira-Received-At` trace headers.
Cloudflare messages get `Received: from cloudflare-email-routing by mail.alterfo.ru with HTTPS`.
The original message bytes and CRLF line endings are preserved.
RFC 2047 words and MIME text bodies decode through `golang.org/x/text`, including windows-1251 and GBK.
The mailbox viewer runs no scripts and loads no remote assets.
The widget lab loads only the shared BDUI CSS and local fonts from `https://mira.alterfo.ru`.
The Worker and endpoint limit the raw message to 10 MiB.

## Build and test

Go 1.26.2.

```sh
go test ./...
go vet ./...
GOOS=freebsd GOARCH=amd64 CGO_ENABLED=0 go build -o bin/mira-mail ./cmd/mail
```

## Widget lab

Open `https://mail.alterfo.ru/lab/` through the existing mail Basic Auth.

- Create or edit one widget by ID.
- Scope: page `all`, `catalog`, or a product slug; locale `all`, `en`, `zh`, or `tr`.
- Each widget has copy A, copy B, a weight for A from 1 to 99, an optional CTA label and link, and a live flag.
- Results show views, clicks, and CTR for each variant.
- Reset results clears the four counters for one widget.
- Admin forms use a double-submit CSRF cookie and a hidden token; the admin page has no scripts.
- Pause a widget by clearing its checkbox. A paused widget receives no new assignments.

The public page asks `GET /api/widget/assign?visitor=<id>&page=<slug>&locale=<code>`.
The server hashes visitor and widget ID with FNV-1a, applies the weight, increments the chosen variant's view count, and returns text plus a link.
`visitor` is a random ID from browser local storage; it is not a name or an email address.
A CTA click sends `POST /api/widget/click` with `{"widget":"...","variant":"A","visitor":"..."}`.
Clicks are counted separately; views are counted at assignment time.
The loader uses `textContent`, validates the destination, and leaves the slot hidden if the API fails.
Counts stay in memory and flush every two seconds and on shutdown. Admin saves flush immediately.
The state file survives restarts. Validate links before editing by hand.

`/api/widget/*` is public and uses `Access-Control-Allow-Origin: *`.
The lab itself stays behind Basic Auth; Caddy must bypass only `/api/inbound` and `/api/widget/*`.

## VPS deployment

The service runs on the shared FreeBSD VPS `vps` at `209.131.70.106`.
It must not alter `radarsvc`, `radar.oleg-sidorkin.ru`, or other existing services.

- Binary: `/usr/local/libexec/mira-mail`
- rc script: `/usr/local/etc/rc.d/mira_mail`; the checked-in copy is `cmd/mail/mira_mail.rc`
- Enable flag: `/etc/rc.conf.d/mira_mail` with `mira_mail_enable="YES"`
- State: `/var/db/mira-mail`
- Log: `/var/log/mira_mail.log`
- Service commands: `ssh vps 'service mira_mail start'`, `stop`, `restart`
- Caddy vhost: `mail.alterfo.ru` in `/usr/local/etc/caddy/Caddyfile`, reverse proxy to `127.0.0.1:8100`
- Caddy bypasses Basic Auth only for `/api/inbound` and `/api/widget/*`; the inbound handler still requires its Bearer token.
- Caddy allows shared styles and fonts from `https://mira.alterfo.ru` for the lab page.
- Caddy access log: `/var/log/caddy/mail.log`
- TLS certificate: Caddy's certificate directory for `mail.alterfo.ru`; the rc script passes both file paths to the service.
- Web credentials: `~/.config/mira/mail-web.env` on the Mac, mode 0600. Only the bcrypt hash is in the Caddyfile.
- Email Worker: `cmd/mail/cloudflare/wrangler.toml`; secret: `MIRA_MAIL_INGEST_TOKEN`.
- Ingest token: `/usr/local/etc/mira-mail/ingest-token`, mode 0600. The rc script passes it as `-ingest-token-file`.

The service uses `daemon -r -f -P /var/run/mira_mail.pid -o /var/log/mira_mail.log`.
The supervisor pidfile is part of the restart contract: a child pidfile would make `service stop` restart the child.

## DNS, Email Routing, and firewall

Reg.ru is the registrar. WhoIs and public DNS report the Cloudflare nameservers `chloe.ns.cloudflare.com` and `cullen.ns.cloudflare.com`.
The `.ru` TLD delegation switched to Cloudflare at 05:33 UTC on 2026-12-22; Cloudflare is now authoritative.
The zone contains the existing GitHub Pages records for `alterfo.ru`, `mira.alterfo.ru`, `www.alterfo.ru`, and `lumen.alterfo.ru`, the `mail.alterfo.ru` A record `209.131.70.106`, and the SMTP records.

Email Routing is not enabled yet. Enable it and add `mira@alterfo.ru` to the Worker routing rule.
Cloudflare will then publish the Email Routing MX, SPF, and DKIM records.
Do not call the receive route proven until a real external message is stored and returned by `/api/messages`.

The host PF config has a narrow inbound rule for TCP 25:

```
pass in quick on $ext_if proto tcp to port 25 keep state (max-src-conn 20, max-src-conn-rate 60/60, src.track 60)
```

Backups made before the mail changes are `/etc/pf.conf.mira-mail.20261222` and `/usr/local/etc/caddy/Caddyfile.mira-mail.20261222`.
The Caddyfile before the Cloudflare ingress change is `/usr/local/etc/caddy/Caddyfile.mira-cloudflare.20261222`.

## Rollout status, 2026-12-22

The VPS mail service is installed and listens on `*:25` and `127.0.0.1:8100`.
The HTTPS mail viewer and API answer; a local STARTTLS submission was accepted and stored.
The Cloudflare Email Worker is deployed, and unauthenticated `/api/inbound` returns 401.

The Cloudflare zone is active and authoritative through the `.ru` TLD delegation (verified 05:33 UTC).
Email Routing is still not enabled; the zone has no MX records, and no external message has been delivered to `mira@alterfo.ru`.
`data/site.json` and the generated site still use `osidorkin85@gmail.com`.
Change that address only after a real external message is stored and visible through `/api/messages`.

HexCore upstream still drops TCP 25 in both directions.
Do not reopen or retest port 25; the intended inbound path is Cloudflare Email Routing.
An SMTP banner reached through the VPS's own SOCKS tunnel is a local hairpin and does not prove internet reachability.
Replying from this mailbox still needs a separate relay or mail client.

## Checks

```sh
whois alterfo.ru | grep -i nserver
dig +tcp alterfo.ru NS @194.190.122.17
dig +short MX alterfo.ru @chloe.ns.cloudflare.com
dig +short A mail.alterfo.ru @chloe.ns.cloudflare.com
curl -sS -o /dev/null -w '%{http_code}\n' https://mail.alterfo.ru/
curl -sS -u "$MIRA_MAIL_WEB_USER:$MIRA_MAIL_WEB_PASSWORD" https://mail.alterfo.ru/api/messages
curl -sS -o /dev/null -w '%{http_code}\n' -X POST -H 'Content-Type: application/json' --data '{}' https://mail.alterfo.ru/api/inbound
curl -sS 'https://mail.alterfo.ru/api/widget/assign?visitor=visitor-0001&page=catalog&locale=en'
ssh vps 'service mira_mail restart; tail -5 /var/log/mira_mail.log'
```

Use the credentials from `~/.config/mira/mail-web.env` for the authenticated request.
A request without credentials returns 401.
An unauthenticated `POST /api/inbound` returns 401 with `WWW-Authenticate: Bearer`.
Its authenticated request needs `Authorization: Bearer $MIRA_MAIL_INGEST_TOKEN`.
After delivery, the newest `GET /api/messages` item should contain the original message.

WhoIs NS can already list Cloudflare while the TLD delegation has changed.
Check both; only the TLD answer proves delegation.
Port 25 probes test the blocked direct SMTP path and are not inbound acceptance evidence.
Use a real external delivery and the stored message as proof.
