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

Back up the database (`DB_URL`) regularly.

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
      ENV: production
    volumes:
      - orbit-data:/data
    restart: unless-stopped

volumes:
  orbit-data:
```

```sh
docker compose up --build
```

The image runs `app serve`. Run migrations in the same image:

```sh
docker compose run --rm app migrate --allow-destructive
```

Keep `.env` out of the image and out of git. Set `JWT_SECRET` through your platform's secret store in production.

## PostgreSQL

The generated `docker-compose.yaml` also has a `postgres` profile with a `postgres:16-alpine` service (data in a volume, health check) and an `app-postgres` service whose `DB_URL` points to it:

```sh
docker compose --profile postgres up --build app-postgres
```

Set `POSTGRES_PASSWORD` in your environment or `.env`; the default is `orbit`, so change it for anything public. Without the profile only the SQLite `app` service runs. Run migrations the same way as above, for example `docker compose --profile postgres run --rm app-postgres migrate`.

Without Docker, point `DB_URL` at your server, for example `postgres://user:pass@host:5432/db?sslmode=require`, and see [Databases](/orbit/guides/databases/) for the differences. Orbit does not move data between SQLite and PostgreSQL.

## Mail and proxies

Set the `SMTP_*` variables and `APP_URL` in production, otherwise [password reset and verification](/orbit/guides/mail/) are disabled. Behind a reverse proxy set `TRUST_PROXY=true` so [rate limiting](/orbit/guides/rate-limiting/) sees client IPs.
