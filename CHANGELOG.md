# Changelog

All notable changes to meetify-monitor are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project aims to follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html)
(while in early development, breaking changes may still land in minor releases).

## [Unreleased]

### Added
- E-mail alerts on down/up (and on start), next to Telegram: `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `MAIL_FROM`, `ALERT_EMAIL_TO`. STARTTLS is used when offered and required before a password is sent; each channel retries on its own.

### Changed
- Default `POLL_INTERVAL` is 60s (was 30s).
- Status page restyled on Meetify's design system: its tokens (`static/tokens.css`, copied from Meetify), self-hosted Geist and JetBrains Mono, in-app top bar, panels, status badges; dark and light themes as in Meetify.

### Fixed
- Status page: a failed render (usually the client closing the connection) is logged instead of calling `http.Error` after the headers were sent, which produced `superfluous response.WriteHeader` noise.
- A failed check is retried (3 attempts, 3s apart, idle connections dropped before each retry) before it is recorded as down; single connection resets and timeouts no longer open one-poll incidents.

### Added
- Telegram alerts (`TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID`): one message when an incident opens (HTTP code with a short explanation of Cloudflare/proxy codes, or the connection error) and one when it closes (how long it was down), plus "Monitor started" on start. Failures inside a maintenance window send nothing. Sending is queued and retried (4 attempts over about 2.5 minutes), never blocks polling, and the token is kept out of logs. Off when either variable is empty.
- Scheduled maintenance windows: failed checks inside a window are recorded as `maintenance` (no incident, excluded from uptime), the page shows a maintenance banner, upcoming windows and blue days in the history. `GET /api/maintenances`, `status: "maintenance"` in `/api/status`.
- Optional private admin build (`-tags admin`, `ADMIN_TOKEN`) for managing windows; the public build ships a no-op `registerAdmin`.
- Status page UI: Meetify logo/favicon (embedded `/static`), Open Graph tags, dark/light theme toggle (choice saved in the browser), mobile layout.
- Status page: HTTP code, uptime streak, avg/p95 response time, 24h response sparkline, 3-colour day history with per-day uptime, incident end time and HTTP code.
- Status page refreshes in place every 30s without a full reload.
- `SITE_URL` env var; `avg_response_ms_24h` / `p95_response_ms_24h` in `/api/status`.
- Initial release: Go poller + SQLite storage + status page.
- `GET /` status page — current state, 24h/7d/30d uptime, 90-day history bar, incident log.
- `GET /api/status` JSON endpoint.
- Docker / Docker Compose deployment, single-container, no external dependencies.
