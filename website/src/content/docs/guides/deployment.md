---
title: Deployment
description: Ship one binary or a Docker image.
sidebar:
  order: 7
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

Back up the SQLite file (`DB_URL`) regularly.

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
