# Otta — backend

Go API behind **[otta.fans](https://otta.fans)**: a link-in-bio page builder where creators
get a customizable public page, publish posts for their people, and grow through invite
(referral) links — with giveaways among the people who joined.

The Vue frontend lives in a separate repo (`referral-system-go` frontend).

## Features

- **Auth** — sign-up confirmed by an email code (the account is created only after the code
  is checked), login, short-lived JWT access tokens + rotating refresh sessions (HMAC-hashed
  in the DB), logout / logout everywhere, password reset by email code, rate limits by IP and
  by email.
- **Public pages** — slug-addressed creator pages (background, avatar, links, music,
  effects), slug availability check and change cooldown, privacy-friendly view counter
  (daily HMAC visitor hashes, no raw IPs stored).
- **Referrals** — personal invite keys, referral list and 7/30-day stats, "whose referral is
  this user", random giveaway draw among your referrals.
- **Posts** — single-author feed for a creator's referrals, cursor pagination on
  `(created_at, id)`, attached media and embeds.
- **Uploads** — direct-to-storage uploads via presigned URLs (Cloudflare R2), background
  processing with libvips (resize, blurhash), per-user quota, cleanup of orphaned files.
- **Background jobs** — [River](https://riverqueue.com) queue on Postgres: upload
  processing, sending emails, periodic cleanup of uploads, page views and expired sessions.

## Tech stack

| | |
|---|---|
| Language | Go 1.27 |
| HTTP | `go-chi/chi` v5, `go-chi/cors` |
| Database | PostgreSQL 18, `pgx` v5, `golang-migrate` |
| Jobs | River (Postgres-backed queue) |
| Storage | Cloudflare R2 (S3 API, `aws-sdk-go-v2`) |
| Images | libvips via `govips`, blurhash |
| Email | Resend HTTP API (log mailer in dev) |
| Config | `koanf` — `config.yaml` + `APP_*` env overrides |
| Logging | `zap` |
| Deploy | Docker Compose, Caddy (auto TLS), GHCR images, GitHub Actions |

## Architecture

Vertical slices: each business feature owns its HTTP handler, service, repository and
SQL, so a change usually stays inside one folder.

```
cmd/referral-system/      entrypoint: config, DB, R2, queue, graceful shutdown
internal/
  config/                 config loading + production secret checks
  features/               one folder per feature
    auth/ user/ referral/ post/ page/ upload/ tier/
      http/  service/  repo/  dto/
  infrastructure/
    http/rest/            router (all routes in chi.go), app wiring in rest/app
    http/middleware/      auth, rate limiter, trusted-proxy client IP
    database/ queue/ mailer/ storage/r2/ imaging/ pkg/
  shared/                 media URLs, embeds, shared errors
migrations/               golang-migrate SQL (up/down)
scripts/                  server ops: nightly backup, Telegram alerts
docs/                     design notes for v2 (subscriptions, monetization)
```

Services depend on small interfaces, not on concrete repos, which keeps them easy to test
and lets optional parts switch off cleanly: without R2 credentials the app still starts and
upload endpoints answer `503`.

## Getting started

### Everything in Docker (recommended)

Needs Docker with Compose. The frontend repo is expected next to this one
(`../referral-system-go`, change with `FRONTEND_DIR`).

```bash
cp .env.example .env
# fill in POSTGRES_PASSWORD and the secrets (openssl rand -hex 32)
docker compose up -d --build
```

This starts Postgres → runs migrations once → backend → frontend (nginx) → Caddy.

- Site: https://localhost (Caddy's local certificate)
- API: https://api.localhost, or directly http://localhost:8080
- Health: `curl http://localhost:8080/health`

In non-production envs emails are not sent: verification and reset codes are printed to the
backend log (`docker compose logs -f backend`).

### Backend locally with `go run`

Needs Go 1.27+, `libvips-dev` and `pkg-config` (cgo), and a Postgres (e.g. only the
`postgres` service from compose, exposed on `127.0.0.1:5433`).

```bash
docker compose up -d postgres migrate
# point APP_POSTGRES_DSN in .env at localhost:5433
go run ./cmd/referral-system
```

### Tests

```bash
go vet ./...
go test ./...
```

## Configuration

Defaults live in `config.yaml`; any `APP_*` environment variable (or `.env`) overrides them.
See [`.env.example`](.env.example) for the full annotated list. The main ones:

| Variable | Purpose |
|---|---|
| `APP_SERVER_ENV` | `local` / `development` / `production` |
| `APP_POSTGRES_DSN` | Postgres connection string (compose sets it itself) |
| `APP_FRONTEND_URL` | frontend origin: links in emails, always allowed by CORS |
| `APP_CORS_ORIGINS` | extra allowed origins, comma-separated |
| `APP_TRUSTED_PROXIES` | proxy CIDRs allowed to set `X-Forwarded-For` |
| `APP_JWT_SECRET_KEY`, `APP_HMAC_SECRET_KEY`, `APP_RECOVERY_CODE_HMAC_SECRET_KEY`, `APP_MAIL_SECRET_KEY` | secrets |
| `APP_R2_*` | Cloudflare R2 credentials and buckets (optional) |
| `APP_RESEND_API_KEY`, `APP_MAIL_FROM` | email sending in production |

With `APP_SERVER_ENV=production` the app **refuses to start** on missing or weak secrets or
a localhost frontend URL.

## API overview

All bodies are JSON. Protected routes need `Authorization: Bearer <access token>`.

| Area | Routes |
|---|---|
| Health | `GET /health` |
| Auth | `POST /auth/register/code`, `/auth/register`, `/auth/login`, `/auth/refresh`, `/auth/logout`, `/auth/logout-all`, `/auth/forgot-password`, `/auth/reset-password`, `/auth/verify-email/send`, `/auth/verify-email` |
| User | `GET /user`, `GET /user/{identifier}`, `PUT /user/changepassword`, `PUT /user/changereferrer`, `PUT /user/avatar`, `POST /user/createkey`, `POST /user/deleteaccount` |
| Referrals | `GET /api/v1/referrals[/{identifier}]`, `GET /api/v1/referral-stats`, `GET /api/v1/referralinfo/{identifier}`, `POST /api/v1/referrals/draw` |
| Posts | `POST /api/v1/posts`, `GET /api/v1/posts/feed`, `GET /api/v1/posts/user[/{identifier}]`, `GET/PUT/DELETE /api/v1/posts/{postID}` |
| Uploads | `POST /api/v1/uploads`, `GET /api/v1/uploads/quota`, `POST /api/v1/uploads/{uploadID}/complete`, `GET/DELETE /api/v1/uploads/{uploadID}` |
| Pages | `GET /api/v1/pages/{slug}` and `POST /api/v1/pages/{slug}/view` (public), `GET/PUT /api/v1/pages/me`, `POST /api/v1/pages`, `PUT /api/v1/pages/me/slug`, `GET /api/v1/pages/slug-available?slug=` |

The full route list is in [`internal/infrastructure/http/rest/chi.go`](internal/infrastructure/http/rest/chi.go).

## Deployment

Production runs on a single Hetzner VPS with the same compose file plus
`docker-compose.prod.yml`, which swaps local builds for images from GHCR:

```bash
# server .env: COMPOSE_FILE=docker-compose.yml:docker-compose.prod.yml, DOMAIN=..., APP_SERVER_ENV=production
docker compose pull && docker compose up -d
```

- **CI** (GitHub Actions): `go vet`, tests, build, Docker build; on `main` the image is
  pushed to `ghcr.io/killerquinn/referral-backend` (`:latest` and `:<sha>`).
- **TLS**: Caddy gets Let's Encrypt certificates for `DOMAIN` and `api.DOMAIN`.
- **Backups**: [`scripts/backup.sh`](scripts/backup.sh) — nightly `pg_dump` to a private R2
  bucket, 30-day retention, restore tested.
- **Monitoring**: [`scripts/alerts.sh`](scripts/alerts.sh) — cron check of load, memory and
  disk with Telegram alerts; external uptime checks for the site and API.

## License

Apache 2.0 — see [`LICENCE.md`](LICENCE.md).

Copyright (c) 2026 Artem.
