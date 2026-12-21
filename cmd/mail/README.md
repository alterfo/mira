# Mira Mail

Mira has one self-hosted mailbox: `mira@alterfo.ru`.
The static site uses this address for orders.
The service only receives mail; it has no outbound or forwarding path.

## Service

- SMTP: `mail.alterfo.ru:25`, with STARTTLS.
- Recipients: `mira@alterfo.ru` and `mira+<tag>@alterfo.ru`; other recipients return 550.
- Web inbox: `https://mail.alterfo.ru/` with HTTP Basic Auth.
- JSON API: `GET /api/messages`, `GET /api/message?id=<id>`, `GET /healthz`.
- The viewer is read-only. It shows the list, decoded text, and the raw message.
- No SMTP AUTH, no outbound delivery, no delete path.
- Limits: 10 MiB per message, 250 MiB mailbox quota, 50 SMTP connections, 15 minute session.
- Storage: `/var/db/mira-mail/inbox/`, one mode-0600 `.eml` file per message.

Messages get `Received`, `X-Mira-Envelope-From`, `X-Mira-Envelope-To`, and `X-Mira-Received-At` trace headers.
The original message bytes and CRLF line endings are preserved.
RFC 2047 words and MIME text bodies decode through `golang.org/x/text`, including windows-1251 and GBK.
The web UI does not run remote scripts or load external assets.

## Build and test

Go 1.26.2.

```sh
go test ./...
go vet ./...
GOOS=freebsd GOARCH=amd64 CGO_ENABLED=0 go build -o bin/mira-mail ./cmd/mail
```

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
- Caddy access log: `/var/log/caddy/mail.log`
- TLS certificate: Caddy's certificate directory for `mail.alterfo.ru`; the rc script passes both file paths to the service.
- Web credentials: `~/.config/mira/mail-web.env` on the Mac, mode 0600. Only the bcrypt hash is in the Caddyfile.

The service uses `daemon -r -f -P /var/run/mira_mail.pid -o /var/log/mira_mail.log`.
The supervisor pidfile is part of the restart contract: a child pidfile would make `service stop` restart the child.

## DNS and firewall

Reg.ru remains the authoritative DNS provider.

- `mail.alterfo.ru` A `209.131.70.106`
- `alterfo.ru` MX `10 mail.alterfo.ru.`

The GitHub Pages records for `alterfo.ru`, `mira.alterfo.ru`, and `www.alterfo.ru` are unchanged.
The host PF config has a narrow inbound rule for TCP 25:

```
pass in quick on $ext_if proto tcp to port 25 keep state (max-src-conn 20, max-src-conn-rate 60/60, src.track 60)
```

Backups made before the mail changes are `/etc/pf.conf.mira-mail.20261222` and `/usr/local/etc/caddy/Caddyfile.mira-mail.20261222`.

## Rollout status, 2026-12-22

DNS, HTTPS, the web viewer, and STARTTLS on the VPS are working.
A local STARTTLS submission through `127.0.0.1:25` was accepted and stored.

The HexCore upstream network drops inbound TCP 25 before packets reach the VPS.
PF sees no matching packets, and external checkers time out while port 443 succeeds.
The provider must open inbound 25 before `mira@alterfo.ru` can receive internet mail.
Do not publish this address in `data/site.json` until an external delivery succeeds.

Outbound TCP 25 is also blocked by the provider.
Replying from this mailbox needs a separate relay or mail client.

## Checks

```sh
dig +short A mail.alterfo.ru @ns1.reg.ru
dig +short MX alterfo.ru @ns1.reg.ru
curl -sS -o /dev/null -w '%{http_code}\n' https://mail.alterfo.ru/
curl -sS -u "$MIRA_MAIL_WEB_USER:$MIRA_MAIL_WEB_PASSWORD" https://mail.alterfo.ru/api/messages
ssh vps 'service mira_mail restart; tail -5 /var/log/mira_mail.log'
```

Use the credentials from `~/.config/mira/mail-web.env` for the authenticated request.
A request without credentials returns 401.
