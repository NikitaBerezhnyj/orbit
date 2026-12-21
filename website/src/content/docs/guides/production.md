---
title: Going to production
description: A checklist from a working project to a deployed container.
sidebar:
  order: 12
---

Work through this list before you expose a project. Each item links to the page that explains it.

## 1. Set the environment

```sh
ENV=production
JWT_SECRET=<at least 32 random characters>
DB_URL=sqlite:/data/orbit.db
APP_URL=https://app.example.com
```

- `ENV=production` turns off development behaviour: mail is no longer printed to the log, and [OpenAPI and Swagger UI](/orbit/guides/openapi/) are off unless you call `app.OpenAPI(true)`.
- `JWT_SECRET` signs access tokens and must be at least 32 characters. Generate one with `openssl rand -base64 48`, keep it in your platform's secret store and never reuse the development value. Changing it signs every user out.
- `APP_URL` is the address of your frontend, used in the links of mails.

All variables are in the [configuration reference](/orbit/reference/configuration/).

## 2. Serve over HTTPS through a reverse proxy

Orbit speaks plain HTTP. Put a reverse proxy such as Caddy or nginx in front of it for TLS:

```
app.example.com {
	reverse_proxy localhost:8080
}
```

For nginx add `proxy_buffering off` and a long `proxy_read_timeout`, because [realtime](/orbit/guides/realtime/) streams stay open (see [Deployment](/orbit/guides/deployment/#storage)).

## 3. Trust the proxy, and only the proxy

Set `TRUST_PROXY=true` so the client IP comes from the last `X-Forwarded-For` value. Without it every request seems to come from the proxy and one shared [rate limit](/orbit/guides/rate-limiting/) bucket applies to all users. With it, make sure the proxy overwrites the header and that the app port is not reachable except through the proxy; otherwise clients can spoof their IP.

## 4. CORS

[CORS](/orbit/guides/cors/) is off by default, which is right for mobile apps, servers and a frontend on the same origin. For a browser frontend on another origin list exactly its origin:

```
CORS_ORIGINS=https://app.example.com
```

Avoid `*` unless the API is public.

## 5. Rate limit groups

The `auth` group allows 10 requests per minute per IP for `/api/auth/`. Adjust it and add groups for routes that are expensive or abusable, such as uploads and your own routes:

```go
app.RateLimit(orbit.RateLimitAuth, 20, time.Minute)
app.RateLimit("uploads", 20, time.Minute, "POST /api/collections/photos/records")
```

Limits are per process. See [Rate limiting](/orbit/guides/rate-limiting/).

## 6. Mail

Set `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS` and `SMTP_FROM`. Without `SMTP_HOST` in production, password reset and verification answer 404. See [Password reset and email verification](/orbit/guides/mail/) and [Mail templates](/orbit/guides/mail-templates/).

## 7. Migrate before you serve

Run `migrate` on every deploy, then `serve`. Review destructive changes before using `--allow-destructive`. See [Migrations](/orbit/guides/migrations/).

## 8. Back up

- SQLite: take a consistent copy with `sqlite3 orbit.db ".backup backup.db"`, never `cp` a live file.
- PostgreSQL: `pg_dump`.
- Local files: back up `STORAGE_PATH`, or use the [S3 plugin](/orbit/guides/s3/).

Test a restore at least once. Details are in [Databases](/orbit/guides/databases/#backups).

## 9. Health and readiness

Point the liveness probe at `GET /health` (200 while the process runs) and the readiness probe at `GET /ready` (200 when the database answers within 2 seconds, otherwise 503). See [Deployment](/orbit/guides/deployment/#health-readiness-and-timeouts).

## 10. Build and run the container

`orbit init` already wrote a `Dockerfile` and a `docker-compose.yaml`. On the server, with the variables above in the environment or in a `.env` that stays out of git and out of the image:

```sh
docker compose run --rm app migrate
docker compose up -d --build app
curl -f http://localhost:8080/ready
```

The data lives in the `orbit-data` volume, so keep it between deploys and back it up.

To run on PostgreSQL use the compose profile, with a real `POSTGRES_PASSWORD`:

```sh
docker compose --profile postgres run --rm app-postgres migrate
docker compose --profile postgres up -d --build app-postgres
```

See [Deployment](/orbit/guides/deployment/#postgresql) and [Databases](/orbit/guides/databases/). SQLite data is not moved to PostgreSQL by deploying; use `orbit transfer` once, see the [CLI reference](/orbit/reference/cli/).
