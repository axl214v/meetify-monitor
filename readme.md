<div align="center">
  <p><strong>Independent uptime monitor for Meetify</strong><br/>
  Polls a health endpoint · SQLite-backed history · public status page</p>

  <p>
    <a href="https://meetify.cc">meetify.cc</a> &nbsp;·&nbsp;
    <a href="https://health.meetify.cc">Live Status</a> &nbsp;·&nbsp;
    <a href="https://github.com/axl214v/Meetify">Meetify</a> &nbsp;·&nbsp;
    <a href="CHANGELOG.md">Changelog</a>
  </p>

  [![License](https://img.shields.io/badge/license-Polyform%20Noncommercial-orange)](LICENSE.md)
  [![Go](https://img.shields.io/badge/go-%3E%3D1.23-00ADD8)](https://go.dev/)
  [![Docker](https://img.shields.io/badge/Docker-Compose-blue)](https://www.docker.com/)
</div>

---

## What is meetify-monitor?

A small, independent Go service that polls a health endpoint on an interval
and serves a public status page — current state, 24h/7d/30d uptime, a
90-day history bar, and an incident log.

It is deliberately decoupled from the Meetify stack — meant to run on a
separate host so it keeps reporting status even if the Meetify server, or
the machine it runs on, goes down entirely.

The live instance tracking meetify.cc is at **[health.meetify.cc](https://health.meetify.cc)**.

## Features

- Polls any HTTP health endpoint on a configurable interval
- SQLite storage (pure Go, no CGO) — single binary, single-file DB
- Status page styled to match Meetify's design system
- `GET /api/status` JSON endpoint for external integrations
- Scheduled maintenance windows — planned downtime is shown as maintenance, not as an outage
- Optional Telegram and e-mail alerts when the target goes down and when it is back up
- Single static binary, small Docker image, no external dependencies

## Self-Hosting

**Requirements:** Docker + Docker Compose.

```bash
git clone https://github.com/axl214v/meetify-monitor.git
cd meetify-monitor

cp .env.example .env   # set TARGET_URL to the service you're monitoring
docker compose up -d --build
```

Open **http://localhost:8080**.

### Configuration (`.env`)

| Variable | Default | Description |
|---|---|---|
| `TARGET_URL` | `http://localhost:3000/api/health` | Endpoint to poll |
| `POLL_INTERVAL` | `60` | Seconds between checks (minimum 10) |
| `SITE_NAME` | `Meetify` | Display name on the status page |
| `SITE_URL` | _(empty)_ | Optional link to the main site, shown in the footer |
| `PORT` | `8080` | HTTP listen port |
| `DOMAIN` | _(empty)_ | Public hostname; when set, serves HTTPS on :443 with an auto-renewed Let's Encrypt certificate (ports 80 and 443 must be reachable) |
| `ACME_EMAIL` | _(empty)_ | Optional contact for Let's Encrypt expiry notices |
| `CERT_DIR` | `<DB dir>/certs` | Certificate cache; keep it on the persistent volume |
| `DB_PATH` | `./data/monitor.db` | SQLite file path |
| `ADMIN_TOKEN` | _(empty)_ | Token for the maintenance admin API/page; only used by builds with `-tags admin` |
| `TELEGRAM_BOT_TOKEN` | _(empty)_ | Bot token for down/up alerts; alerts are off when this or the chat id is empty |
| `TELEGRAM_CHAT_ID` | _(empty)_ | Chat, group or channel (`-100…`) that gets the alerts; the bot must be a member (admin for a channel) |
| `SMTP_HOST` | _(empty)_ | Mail server for down/up alerts; mail is off when this or `ALERT_EMAIL_TO` is empty |
| `SMTP_PORT` | `25` | `25`/`587`: STARTTLS when offered (required with `SMTP_USER`); `465`: implicit TLS |
| `SMTP_USER` / `SMTP_PASSWORD` | _(empty)_ | Optional login; not needed to deliver to a mailbox of the mail server itself |
| `MAIL_FROM` | `monitor@localhost` | Sender address of alert mails |
| `ALERT_EMAIL_TO` | _(empty)_ | Comma-separated recipients |
| `TRUSTED_PROXIES` | _(empty)_ | Admin build only: extra proxy CIDRs (comma-separated) whose `CF-Connecting-IP` is trusted; Cloudflare ranges are built in |

## Technology Stack

| Layer | Technology |
|---|---|
| Language | Go 1.23 |
| Storage | SQLite (`modernc.org/sqlite`, no CGO) |
| Web | `net/http`, `html/template` |
| Infrastructure | Docker, single-container deploy |

## Architecture

```
poller (goroutine, every N seconds)
  → GET TARGET_URL
  → SQLite: checks + incidents

HTTP server
  → GET /              status page (HTML)
  → GET /api/status    current status + uptime % (JSON)
  → GET /api/maintenances  active + upcoming maintenance windows (JSON)
```

### Built-in HTTPS

Set `DOMAIN=health.example.com` in `.env` (DNS pointing at the host) and `docker compose up -d --build`.
The app obtains a Let's Encrypt certificate on first request, renews it automatically, serves
HTTPS on `:443` and redirects `:80` to it — no extra proxy container. Certificates are cached
in the `monitor-data` volume, so restarts don't re-issue them.

### Behind Cloudflare

When proxied through Cloudflare, use SSL/TLS mode **Full (strict)** and restrict the
origin port to [Cloudflare's IP ranges](https://www.cloudflare.com/ips/) (or bind it to
`127.0.0.1` via `HOST_BIND`). The client IP used for admin rate limiting is taken from
`CF-Connecting-IP` only when the request comes from a Cloudflare address, so it can't be
spoofed by hitting the origin directly.

Run it behind your own reverse proxy (Nginx, Caddy, Cloudflare) for TLS and
to put it on a subdomain like `health.meetify.cc`.

## Roadmap

- [ ] Multi-target monitoring (more than one URL per instance)
- [x] Telegram alert on status change
- [x] E-mail alert on status change
- [ ] Webhook/email alert on status change
- [ ] Response-time graph on the status page

## Contributing

Pull requests are welcome — see [contributing.md](contributing.md).

## License

Licensed under the **Polyform Noncommercial License 1.0.0** — see [LICENSE.md](LICENSE.md).

- **Personal / educational / self-hosted use:** free
- **Commercial use:** requires a separate license — [legal@meetify.cc](mailto:legal@meetify.cc)

---

<div align="center">
  <sub>Built by <a href="https://github.com/axl214v">axl214v</a> · part of the <a href="https://github.com/axl214v/Meetify">Meetify</a> project</sub>
</div>
