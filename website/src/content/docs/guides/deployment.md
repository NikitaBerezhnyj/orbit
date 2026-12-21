---
title: Deployment
description: Ship one binary or a Docker image.
sidebar:
  order: 11
---

## Binary

Your project is an ordinary Go program with no CGO, so it builds into one static binary:

```sh
CGO_ENABLED=0 go build -o app .
```

Cross-compile with `GOOS` and `GOARCH`. On the server set the [configuration](/orbit/reference/configuration/) in the environment, then run:

```sh
JWT_SECRET=... ENV=production DB_URL=sqlite:/var/lib/myapp/orbit.db ./app migrate
JWT_SECRET=... ENV=production DB_URL=sqlite:/var/lib/myapp/orbit.db ./app serve
```

`serve` is the default command. Run `migrate` before `serve` on every deploy, so pending destructive changes are resolved on purpose. Use `migrate --allow-destructive` only when you have reviewed them. The server shuts down gracefully on SIGINT and SIGTERM.

Back up the database (`DB_URL`) regularly, see [Backups](/orbit/guides/databases/#backups), and the directory `STORAGE_PATH` if you keep [files](/orbit/guides/files/) on local disk.

## Docker

`orbit init` writes a multi-stage `Dockerfile` (Go build with CGO off, alpine runtime, non-root user) and a `docker-compose.yaml` with a volume for the database:

```yaml
services:
  app:
    build: .
    ports:
      - "8080:8080"
    env_file: .env
    environment:
      DB_URL: sqlite:/data/orbit.db
      STORAGE_PATH: /data/files
      ENV: production
    volumes:
      - orbit-data:/data
      - orbit-files:/data/files
    restart: unless-stopped

volumes:
  orbit-data:
  orbit-files:
```

```sh
docker compose up --build
```

The image runs `app serve`. Run migrations in the same image:

```sh
docker compose run --rm app migrate --allow-destructive
```

Keep `.env` out of the image and out of git. Set `JWT_SECRET` through your platform's secret store in production.

## Storage

Uploaded files live in the `orbit-files` volume (`STORAGE_PATH=/data/files`); the generated `.gitignore` ignores `orbit-files/`. Without a volume, files are lost with the container. With several instances or no persistent disk, use the [S3 plugin](/orbit/guides/s3/) instead. The server also holds [realtime](/orbit/guides/realtime/) streams open, so a reverse proxy must not buffer responses or time out idle connections before the 25-second keep-alive; for nginx set `proxy_buffering off`.

## PostgreSQL

The generated `docker-compose.yaml` also has a `postgres` profile with a `postgres:16-alpine` service (data in a volume, health check) and an `app-postgres` service whose `DB_URL` points to it:

```sh
docker compose --profile postgres up --build app-postgres
```

Set `POSTGRES_PASSWORD` in your environment or `.env`; the default is `orbit`, so change it for anything public. Without the profile only the SQLite `app` service runs. Run migrations the same way as above, for example `docker compose --profile postgres run --rm app-postgres migrate`.

Without Docker, point `DB_URL` at your server, for example `postgres://user:pass@host:5432/db?sslmode=require`, and see [Databases](/orbit/guides/databases/) for the differences. Orbit does not move data between SQLite and PostgreSQL.

## Health, readiness and timeouts

`GET /health` answers 200 as long as the process runs: use it as a liveness probe. `GET /ready` answers 200 when the database answers a ping within 2 seconds and 503 otherwise, without details: use it as a readiness probe, so a load balancer stops sending traffic to an instance that lost its database.

The server sets `ReadHeaderTimeout` to 10 seconds, `ReadTimeout` to 5 minutes for the whole request and `IdleTimeout` to 2 minutes. There is no `WriteTimeout`, because [realtime](/orbit/guides/realtime/) streams and file downloads are long-lived.

## Mail and proxies

Set the `SMTP_*` variables and `APP_URL` in production, otherwise [password reset and verification](/orbit/guides/mail/) are disabled. Behind a reverse proxy set `TRUST_PROXY=true` so [rate limiting](/orbit/guides/rate-limiting/) sees client IPs.
